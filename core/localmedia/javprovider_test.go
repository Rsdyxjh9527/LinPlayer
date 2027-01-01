package localmedia

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync/atomic"
	"testing"
	"time"
)

func readFixture(t *testing.T, name string) []byte {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("read fixture %s: %v", name, err)
	}
	return raw
}

func TestParseGetavPage(t *testing.T) {
	meta := parseGetavPage(readFixture(t, "getav-ssis573.html"), "SSIS-573")
	if meta == nil {
		t.Fatal("parseGetavPage returned nil")
	}
	if !strings.Contains(meta.Title, "今天又让后辈") || strings.Contains(meta.Title, "SSIS-573") ||
		strings.Contains(meta.Title, "无码") || strings.HasSuffix(meta.Title, "miru") {
		t.Fatalf("title not cleaned: %q", meta.Title)
	}
	if len(meta.Actors) != 3 || meta.Actors[2] != "miru" {
		t.Fatalf("actors: %v", meta.Actors)
	}
	if meta.Studio != "S1" {
		t.Fatalf("studio normalized expected S1, got %q", meta.Studio)
	}
	if meta.PremiereDate != "2022-11-09" {
		t.Fatalf("premiere date: %q", meta.PremiereDate)
	}
	if meta.RuntimeSecs != 2*3600+29*60+54 {
		t.Fatalf("runtime: %v", meta.RuntimeSecs)
	}
	if !strings.HasSuffix(meta.PosterURL, ".avif") {
		t.Fatalf("poster: %q", meta.PosterURL)
	}
	if len(meta.Genres) == 0 || meta.Director == "" {
		t.Fatalf("genres/director missing: %+v", meta)
	}

	meta2 := parseGetavPage(readFixture(t, "getav-abp984.html"), "ABP-984")
	if meta2 == nil || meta2.Studio != "Prestige" || !isJPEGURL(meta2.PosterURL) {
		t.Fatalf("abp-984 parse: %+v", meta2)
	}
	if strings.HasSuffix(meta2.Title, "凉森玲梦") {
		t.Fatalf("trailing actor not stripped: %q", meta2.Title)
	}
}

func TestParseJavBusPage(t *testing.T) {
	meta := parseJavBusPage(readFixture(t, "javbus-ssis573.html"), "SSIS-573", "https://www.javbus.com")
	if meta == nil {
		t.Fatal("parseJavBusPage returned nil")
	}
	if strings.Contains(meta.Title, "SSIS-573") || meta.Title == "" {
		t.Fatalf("title: %q", meta.Title)
	}
	if meta.PosterURL != "https://www.javbus.com/pics/cover/8x2z_b.jpg" {
		t.Fatalf("poster absolutized: %q", meta.PosterURL)
	}
	if meta.PremiereDate != "2022-11-08" || meta.RuntimeSecs != 150*60 {
		t.Fatalf("date/runtime: %q %v", meta.PremiereDate, meta.RuntimeSecs)
	}
	if meta.Studio != "S1" || len(meta.Actors) != 1 || meta.Actors[0] != "miru" || len(meta.Genres) != 2 {
		t.Fatalf("studio/actors/genres: %+v", meta)
	}
	// 年龄验证页（无 h3 标题）按查无处理
	if parseJavBusPage([]byte("<title>Age Verification JavBus</title>"), "SSIS-573", "https://www.javbus.com") != nil {
		t.Fatal("verify page must parse to nil")
	}
}

func TestJavProviderFetchMergeCacheAndCooldown(t *testing.T) {
	getavBody := readFixture(t, "getav-ssis573.html")
	busBody := readFixture(t, "javbus-ssis573.html")
	var getavHits, busHits atomic.Int32
	getavSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		getavHits.Add(1)
		if strings.Contains(r.URL.Path, "zzzz-999") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(getavBody)
	}))
	defer getavSrv.Close()
	busSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		busHits.Add(1)
		if strings.Contains(r.URL.Path, "ZZZZ-999") {
			w.WriteHeader(http.StatusNotFound)
			return
		}
		_, _ = w.Write(busBody)
	}))
	defer busSrv.Close()

	p := NewJavProvider()
	p.GetavBase = getavSrv.URL
	p.JavBusBase = busSrv.URL
	p.CacheDir = t.TempDir()
	p.MinInterval = 0

	meta, err := p.Fetch(context.Background(), "ssis-573")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	// getav 中文标题为主，封面换成 JavBus JPG
	if !strings.Contains(meta.Title, "今天又让后辈") {
		t.Fatalf("merged title: %q", meta.Title)
	}
	if !isJPEGURL(meta.PosterURL) || !strings.Contains(meta.PosterURL, "/pics/cover/") {
		t.Fatalf("poster should be javbus jpg: %q", meta.PosterURL)
	}
	if meta.Source != "getav+javbus" {
		t.Fatalf("source: %q", meta.Source)
	}
	// 第二次走缓存，不再打源站
	if _, err := p.Fetch(context.Background(), "SSIS-573"); err != nil {
		t.Fatalf("fetch cached: %v", err)
	}
	if getavHits.Load() != 1 || busHits.Load() != 1 {
		t.Fatalf("cache miss: getav=%d bus=%d", getavHits.Load(), busHits.Load())
	}
	// 两站都 404 → ErrJavNotFound 且负缓存
	if _, err := p.Fetch(context.Background(), "ZZZZ-999"); !errors.Is(err, ErrJavNotFound) {
		t.Fatalf("not found err: %v", err)
	}
	hits := getavHits.Load()
	if _, err := p.Fetch(context.Background(), "ZZZZ-999"); !errors.Is(err, ErrJavNotFound) {
		t.Fatalf("not found cached err: %v", err)
	}
	if getavHits.Load() != hits {
		t.Fatal("negative cache not used")
	}
}

func TestJavProviderGetav403CooldownFallsBackToJavBus(t *testing.T) {
	busBody := readFixture(t, "javbus-ssis573.html")
	var getavHits atomic.Int32
	getavSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		getavHits.Add(1)
		w.WriteHeader(http.StatusForbidden)
	}))
	defer getavSrv.Close()
	busSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(busBody)
	}))
	defer busSrv.Close()

	p := NewJavProvider()
	p.GetavBase = getavSrv.URL
	p.JavBusBase = busSrv.URL
	p.CacheDir = t.TempDir()
	p.MinInterval = 0

	meta, err := p.Fetch(context.Background(), "SSIS-573")
	if err != nil || meta == nil || meta.Source != "javbus" {
		t.Fatalf("fallback meta: %+v err=%v", meta, err)
	}
	// 冷却期内再抓别的番号不再打 getav
	p.CacheDir = t.TempDir()
	p.mem = map[string]javCacheEntry{}
	if _, err := p.Fetch(context.Background(), "ABP-984"); err != nil {
		t.Fatalf("cooldown fetch: %v", err)
	}
	if getavHits.Load() != 1 {
		t.Fatalf("getav hit during cooldown: %d", getavHits.Load())
	}
}

// getav 封面 AVIF + JavBus 被挡时，探 DMM JPG 替代（SSIS-573 真机空白）。
func TestJavProviderAVIFPosterUpgradesToDMM(t *testing.T) {
	getavBody := readFixture(t, "getav-ssis573.html")
	getavSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(getavBody)
	}))
	defer getavSrv.Close()
	busSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusForbidden)
	}))
	defer busSrv.Close()
	var dmmPath string
	dmmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		dmmPath = r.URL.Path
		_, _ = w.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0})
	}))
	defer dmmSrv.Close()

	p := NewJavProvider()
	p.GetavBase = getavSrv.URL
	p.JavBusBase = busSrv.URL
	p.DMMBase = dmmSrv.URL
	p.CacheDir = t.TempDir()
	p.MinInterval = 0

	meta, err := p.Fetch(context.Background(), "SSIS-573")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if dmmPath != "/digital/video/ssis00573/ssis00573pl.jpg" {
		t.Fatalf("dmm path: %q", dmmPath)
	}
	if !strings.HasSuffix(meta.PosterURL, "ssis00573pl.jpg") {
		t.Fatalf("poster should be DMM jpg: %q", meta.PosterURL)
	}
	if javMetaComplete(&MovieItem{PosterURL: "https://x/a.avif", Genres: []string{"a"}}) {
		t.Fatal("AVIF poster must not count as complete")
	}
}

// JavBus 防盗链封面也要探 DMM 替代（MIDV-236 真机空白，DMM 图存在）；
// 日文标题缓存过期后重抓升级中文，失败回退缓存。
func TestJavProviderJavBusPosterDMMAndIncompleteCacheRefetch(t *testing.T) {
	getavBody := readFixture(t, "getav-ssis573.html")
	busBody := readFixture(t, "javbus-ssis573.html")
	var getavHits atomic.Int32
	getavSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		getavHits.Add(1)
		_, _ = w.Write(getavBody)
	}))
	defer getavSrv.Close()
	// 真机 JavBus 封面在 pics.javbus.com 图床，fixture 里改成绝对地址
	busBody = []byte(strings.ReplaceAll(string(busBody),
		"/pics/cover/8x2z_b.jpg", "https://pics.javbus.com/cover/8x2z_b.jpg"))
	busSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write(busBody)
	}))
	defer busSrv.Close()
	dmmSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte{0xFF, 0xD8, 0xFF, 0xE0, 0, 0})
	}))
	defer dmmSrv.Close()

	p := NewJavProvider()
	p.GetavBase = getavSrv.URL
	p.JavBusBase = busSrv.URL
	p.DMMBase = dmmSrv.URL
	p.CacheDir = t.TempDir()
	p.MinInterval = 0

	// 预置旧缓存：JavBus 日文标题 + pics.javbus.com 封面，已过期
	old := &JavMeta{
		Code: "MIDV-236", Title: "大切な彼女がクラスのDQN達に",
		PosterURL: "https://pics.javbus.com/cover/xxxx_b.jpg", Source: "javbus",
	}
	p.cachePut("MIDV-236", javCacheEntry{
		At: time.Now().Add(-time.Hour).Unix(), Meta: old,
	})
	meta, err := p.Fetch(context.Background(), "MIDV-236")
	if err != nil {
		t.Fatalf("fetch: %v", err)
	}
	if getavHits.Load() == 0 {
		t.Fatal("incomplete cache must refetch getav")
	}
	if hasKana(meta.Title) {
		t.Fatalf("title should upgrade to Chinese, got %q", meta.Title)
	}
	if !strings.Contains(meta.PosterURL, "midv00236pl.jpg") {
		t.Fatalf("poster should upgrade to DMM jpg, got %q", meta.PosterURL)
	}
	if javMetaComplete(&MovieItem{Title: "【MIDV-236】大切な彼女", PosterURL: "https://x/a.jpg"}) {
		t.Fatal("kana title must not count as complete")
	}
	if !posterNeedsDMM("https://pics.javbus.com/cover/x_b.jpg") ||
		posterNeedsDMM("https://pics.dmm.co.jp/digital/video/x/xpl.jpg") {
		t.Fatal("posterNeedsDMM host判定错误")
	}
}
