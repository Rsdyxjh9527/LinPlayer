package localmedia

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"

	"linplayer/core/source"
)

func TestExtractJavCode(t *testing.T) {
	cases := map[string]string{
		"【SSIS-573】今天又让后辈.mp4":        "SSIS-573",
		"abp_984.mp4":                 "ABP-984",
		"ABP984.mp4":                  "ABP-984",
		"START-599.mp4":               "START-599",
		"FC2-PPV-1234567.mp4":         "FC2-PPV-1234567",
		"fc2ppv1234567.mp4":           "FC2-PPV-1234567",
		"漆黑的射干无删减合并.mp4":              "",
		"Movie.2024.1080p.WEB-DL.mkv": "",
		"IDB_restored_wm.mp4":         "",
	}
	for name, want := range cases {
		if got := extractJavCode(name); got != want {
			t.Errorf("extractJavCode(%q) = %q, want %q", name, got, want)
		}
	}
	if javCategory("濑户环奈/【SNOS-038】标题.mp4") != "濑户环奈" {
		t.Fatal("category from first segment")
	}
	if javCategory("【SSIS-573】标题.mp4") != "" {
		t.Fatal("root file category empty")
	}
	if !javIs4K("精品4K/【ABP-984】标题 4K版.mp4") || javIs4K("凉森玲梦/【ABP-984】标题.mp4") {
		t.Fatal("4k path segment detection")
	}
}

// fake115FS 模拟 115 驱动：RelPath 只填文件名、带 PickCode。
type fake115FS struct {
	tree map[string][]FileNode
}

func (f *fake115FS) Kind() string { return "115" }
func (f *fake115FS) Capabilities() FSCapabilities {
	return FSCapabilities{IsRemote: true, SupportsSubtitle: true, MaxSafeThreads: 2}
}
func (f *fake115FS) ProbeRoot(_ context.Context, _, _ string) error { return nil }
func (f *fake115FS) ListDir(_ context.Context, _, dirID string) ([]FileNode, error) {
	return f.tree[dirID], nil
}
func (f *fake115FS) ResolvePlay(_ context.Context, _ string, node FileNode) (*source.ResolvedPlay, error) {
	rp := source.Simple("https://115.example/"+node.PickCode, node.Name, nil)
	return &rp, nil
}

func TestScannerJavBranchEndToEnd(t *testing.T) {
	getavBody := readFixture(t, "getav-ssis573.html")
	busBody := readFixture(t, "javbus-ssis573.html")
	var getavHits atomic.Int32
	getavSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		getavHits.Add(1)
		_, _ = w.Write(getavBody)
	}))
	defer getavSrv.Close()
	busSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(busBody)
	}))
	defer busSrv.Close()

	fs := &fake115FS{tree: map[string][]FileNode{
		"root": {
			{ID: "dir-miru", Name: "miru", RelPath: "miru", IsDir: true},
			{ID: "dir-4k", Name: "精品4K", RelPath: "精品4K", IsDir: true},
			{ID: "f-nocode", Name: "漆黑的射干无删减合并.mp4", RelPath: "漆黑的射干无删减合并.mp4", Size: 1 << 30, ModTime: 100, PickCode: "pc-nocode"},
		},
		"dir-miru": {
			{ID: "f-ssis", Name: "【SSIS-573】今天又让后辈.mp4", RelPath: "【SSIS-573】今天又让后辈.mp4", Size: 12 << 30, ModTime: 100, PickCode: "pc-ssis"},
		},
		"dir-4k": {
			{ID: "f-ssis4k", Name: "【SSIS-573】今天又让后辈 4K版.mp4", RelPath: "【SSIS-573】今天又让后辈 4K版.mp4", Size: 41 << 30, ModTime: 100, PickCode: "pc-ssis4k"},
		},
	}}

	store := NewStore(t.TempDir())
	scanner := NewScanManager(store, NewTMDBClient(), nil)
	scanner.FSResolver = func(string) (MediaFS, error) { return fs, nil }
	prov := NewJavProvider()
	prov.GetavBase = getavSrv.URL
	prov.JavBusBase = busSrv.URL
	prov.CacheDir = t.TempDir()
	prov.MinInterval = 0
	scanner.Jav = prov
	// 无番号文件走 TMDB 路径；无 Key 时应进 Unmatched 而不是整轮失败。
	scanner.TMDB.APIKey = ""

	cfg := DefaultSourceScrapeConfig()
	cfg.ScanRoots = []string{"root"}
	if _, err := store.SaveSourceConfig("srv115", cfg); err != nil {
		t.Fatal(err)
	}
	// 规则默认最小体积可能过滤测试文件，放宽。
	rules := CurrentRules()
	_ = rules
	scanner.Rules = mustCompileRules(t, 1)

	if err := scanner.RunScanSync(context.Background(), "srv115", false); err != nil {
		t.Fatalf("scan: %v", err)
	}
	idx := store.LoadIndex("srv115")
	movie := idx.Movies[JavItemID("SSIS-573")]
	if movie == nil {
		t.Fatalf("jav movie missing, movies=%v unmatched=%v", keysOf(idx.Movies), keysOf(idx.Unmatched))
	}
	if !strings.HasPrefix(movie.Title, "【SSIS-573】") || !strings.Contains(movie.Title, "今天又让后辈") {
		t.Fatalf("title: %q", movie.Title)
	}
	if movie.Code != "SSIS-573" || movie.Category != "miru" {
		t.Fatalf("code/category: %q %q", movie.Code, movie.Category)
	}
	if len(movie.Versions) != 2 {
		t.Fatalf("versions merged expected 2, got %d", len(movie.Versions))
	}
	// 4K 版排前面（ParsedHeight 2160），PickCode 与全路径都透传
	v0 := movie.Versions[0]
	if v0.FileID != "f-ssis4k" || v0.PickCode != "pc-ssis4k" || v0.RelPath != "精品4K/【SSIS-573】今天又让后辈 4K版.mp4" {
		t.Fatalf("4k binding: %+v", v0)
	}
	if movie.PosterURL == "" || len(movie.People) == 0 || movie.People[0].Type != "Director" {
		t.Fatalf("poster/people: %q %+v", movie.PosterURL, movie.People)
	}
	if _, ok := idx.Unmatched["f-nocode"]; !ok {
		t.Fatalf("no-code file should be unmatched: %v", keysOf(idx.Unmatched))
	}

	// 增量第二轮：指纹未变跳过，不再打源站
	hits := getavHits.Load()
	if err := scanner.RunScanSync(context.Background(), "srv115", false); err != nil {
		t.Fatalf("rescan: %v", err)
	}
	if getavHits.Load() != hits {
		t.Fatal("incremental scan refetched provider")
	}
}

func keysOf[V any](m map[string]V) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func mustCompileRules(t *testing.T, minBytes int64) *CompiledRules {
	t.Helper()
	// 复用现有测试的规则构造方式：默认规则包 + 放宽最小体积。
	r := CurrentRules()
	if r == nil {
		t.Fatal("no current rules")
	}
	cp := *r
	cp.Pack.Ignore.MinVideoBytes = minBytes
	return &cp
}
