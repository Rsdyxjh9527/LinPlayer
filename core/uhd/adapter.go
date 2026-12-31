package uhd

import (
	"context"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"sync"
	"time"

	"linplayer/core/account"
	"linplayer/core/config"
	"linplayer/core/emby"
	"linplayer/core/httpx"
)

type itemMeta struct {
	Kind       string // "movie" | "tv" | "season" | "episode" | "person"
	SeriesID   string
	SeriesName string
	SeasonID   string
	SeasonNo   int64
}

// Adapter 将 UHD 流媒体 API 适配为 emby.Provider，使现有 Emby UI 完整复用于 UHD 账号。
type Adapter struct {
	client *Client

	metaMu sync.RWMutex
	meta   map[string]itemMeta

	cursorMu sync.Mutex
	cursors  map[string]map[int]string // queryKey -> startIndex -> cursor

	genreMu    sync.RWMutex
	genreNames map[string][]string // apiBase -> genre names

	statesMu    sync.Mutex
	statesKey   string
	statesLimit int
	statesAt    time.Time
	statesData  *PlaybackStatesData

	clockOnce    sync.Once
	clockMu      sync.RWMutex
	clockOffsets map[string]int64 // origin -> (serverUnix - clientUnix) 秒
}

type clockTrackingTransport struct {
	base    http.RoundTripper // nil 时动态取 httpx.EmbyClient().Transport
	adapter *Adapter
}

func (t *clockTrackingTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	rt := t.base
	if rt == nil {
		rt = httpx.EmbyClient().Transport
	}
	if rt == nil {
		rt = http.DefaultTransport
	}
	resp, err := rt.RoundTrip(req)
	if resp != nil && req != nil && req.URL != nil && t.adapter != nil {
		if d := resp.Header.Get("Date"); d != "" {
			t.adapter.recordServerDate(req.URL.Scheme+"://"+req.URL.Host, d, time.Now())
		}
	}
	return resp, err
}

func originKeyOf(rawURL string) string {
	s := strings.TrimSpace(rawURL)
	if s == "" {
		return ""
	}
	u, err := url.Parse(s)
	if err != nil || u.Scheme == "" || u.Host == "" {
		return config.CanonicalServer(s)
	}
	return config.CanonicalServer(u.Scheme + "://" + u.Host)
}

func (a *Adapter) ensureClockClient() {
	if a == nil || a.client == nil {
		return
	}
	a.clockOnce.Do(func() {
		if a.client.httpClient == nil {
			a.client.httpClient = &http.Client{
				Transport: &clockTrackingTransport{adapter: a},
			}
			return
		}
		if _, already := a.client.httpClient.Transport.(*clockTrackingTransport); already {
			return
		}
		orig := a.client.httpClient
		cp := *orig
		cp.Transport = &clockTrackingTransport{
			base:    orig.Transport,
			adapter: a,
		}
		a.client.httpClient = &cp
	})
}

func (a *Adapter) recordServerDate(serverURL, dateHeader string, localNow time.Time) {
	if a == nil {
		return
	}
	srvTime, err := http.ParseTime(strings.TrimSpace(dateHeader))
	if err != nil {
		return
	}
	key := originKeyOf(serverURL)
	if key == "" {
		return
	}
	sample := srvTime.Unix() - localNow.Unix()
	a.clockMu.Lock()
	if a.clockOffsets == nil {
		a.clockOffsets = map[string]int64{}
	}
	prev, ok := a.clockOffsets[key]
	if !ok {
		a.clockOffsets[key] = sample
	} else {
		diff := sample - prev
		if diff < 0 {
			diff = -diff
		}
		if diff >= 120 {
			// 大幅跳变（用户校准系统时间或切时区）直接跟新值
			a.clockOffsets[key] = sample
		} else {
			a.clockOffsets[key] = int64(float64(prev)*0.7 + float64(sample)*0.3)
		}
	}
	a.clockMu.Unlock()
}

func (a *Adapter) clockOffsetFor(serverURL string) int64 {
	if a == nil {
		return 0
	}
	key := originKeyOf(serverURL)
	if key == "" {
		return 0
	}
	a.clockMu.RLock()
	off := a.clockOffsets[key]
	a.clockMu.RUnlock()
	return off
}

var defaultAdapter *Adapter

// Default 返回全局 UHD Client。
func Default() *Client {
	if defaultAdapter == nil {
		return NewClient()
	}
	return defaultAdapter.client
}

// initAdapter 初始化适配器并向 emby / account 注册钩子。
func initAdapter() {
	defaultAdapter = &Adapter{
		client:       NewClient(),
		meta:         map[string]itemMeta{},
		cursors:      map[string]map[int]string{},
		genreNames:   map[string][]string{},
		clockOffsets: map[string]int64{},
	}
	defaultAdapter.ensureClockClient()
	emby.RegisterBackend("uhd", defaultAdapter)

	account.SyncLinesHook = func(ctx context.Context, acc *config.Account) (int, error) {
		n, err := defaultAdapter.SyncLines(ctx, acc)
		if err != nil {
			return n, classifyUHDErr(err)
		}
		return n, nil
	}
	account.ProbeAccountHook = func(ctx context.Context, acc *config.Account, lineURL string) *int64 {
		return defaultAdapter.ProbeLine(ctx, acc, lineURL)
	}
}

func (a *Adapter) remember(id string, m itemMeta) {
	if id == "" || m.Kind == "" {
		return
	}
	a.metaMu.Lock()
	if len(a.meta) > 10000 {
		a.meta = map[string]itemMeta{}
	}
	prev := a.meta[id]
	if m.SeriesID == "" {
		m.SeriesID = prev.SeriesID
	}
	if m.SeriesName == "" {
		m.SeriesName = prev.SeriesName
	}
	if m.SeasonID == "" {
		m.SeasonID = prev.SeasonID
	}
	if m.SeasonNo == 0 {
		m.SeasonNo = prev.SeasonNo
	}
	a.meta[id] = m
	a.metaMu.Unlock()
}

func (a *Adapter) lookup(id string) (itemMeta, bool) {
	a.metaMu.RLock()
	defer a.metaMu.RUnlock()
	m, ok := a.meta[id]
	return m, ok
}

// AccountMode 读取账号保存的馆模式（normal / anime），默认 normal。
func AccountMode(acc *config.Account) string {
	if acc == nil {
		return "normal"
	}
	raw := acc.RestValue("uhd_mode")
	if len(raw) == 0 {
		return "normal"
	}
	s := strings.Trim(string(raw), `"`)
	if s == "anime" {
		return "anime"
	}
	return "normal"
}

func (a *Adapter) modeOf(s *emby.Session) string {
	if acc := config.Current().Resolve(s.Server); acc != nil {
		return AccountMode(acc)
	}
	return "normal"
}

// SyncLines 从 UHD_BASE 拉取最新播放线路列表并合入账号（保留各线路真实 domain ID）。
func (a *Adapter) SyncLines(ctx context.Context, acc *config.Account) (int, error) {
	a.ensureClockClient()
	domains, err := a.client.PlaybackDomains(ctx, acc.Server, acc.Token)
	if err != nil {
		return 0, err
	}
	sort.SliceStable(domains, func(i, j int) bool {
		return domains[i].SortOrder < domains[j].SortOrder
	})
	activeURL := config.NormLineURL(acc.DirectLineURL())
	existingByURL := map[string]int{}
	for i, l := range acc.Lines {
		existingByURL[config.NormLineURL(l.URL)] = i
	}
	added := 0
	for _, d := range domains {
		u := config.NormLineURL(d.Domain)
		if u == "" {
			continue
		}
		remark := d.Description
		if remark == "" {
			remark = "UHD 线路"
		}
		if idx, ok := existingByURL[u]; ok {
			// 更新真实 domain ID（供 /playback/domains/{domain_id}/resolve 使用）
			acc.Lines[idx].ID = d.ID
			if acc.Lines[idx].Name == "" {
				acc.Lines[idx].Name = d.Name
			}
			continue
		}
		r := remark
		name := d.Name
		if name == "" {
			name = d.ID
		}
		acc.Lines = append(acc.Lines, config.ServerLine{
			ID:     d.ID,
			Name:   name,
			URL:    u,
			Remark: &r,
		})
		existingByURL[u] = len(acc.Lines) - 1
		added++
	}
	// 如果之前没设过线路且刚拉到线路，自动切到排序第一条 API_BASE
	if len(acc.Lines) > 0 {
		found := false
		for i, l := range acc.Lines {
			if config.NormLineURL(l.URL) == activeURL {
				acc.ActiveLine = i
				found = true
				break
			}
		}
		if !found {
			acc.ActiveLine = 0
		}
	}
	return added, nil
}

// ProbeLine 探测单条 UHD API 线路延迟（使用 /api/v1/stream/traffic/me）。
func (a *Adapter) ProbeLine(ctx context.Context, acc *config.Account, lineURL string) *int64 {
	pctx, cancel := context.WithTimeout(ctx, 6*time.Second)
	defer cancel()
	u := strings.TrimRight(strings.TrimSpace(lineURL), "/") + "/api/v1/stream/traffic/me"
	req, err := http.NewRequestWithContext(pctx, http.MethodGet, u, nil)
	if err != nil {
		return nil
	}
	req.Header.Set("Authorization", acc.Token)
	req.Header.Set("User-Agent", httpx.UA())
	t0 := time.Now()
	resp, err := httpx.EmbyClient().Do(req)
	if err != nil {
		return nil
	}
	defer resp.Body.Close()
	if d := resp.Header.Get("Date"); d != "" {
		a.recordServerDate(u, d, time.Now())
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil
	}
	ms := time.Since(t0).Milliseconds()
	return &ms
}

// ResolveMediaBase 解析当前线路的 MEDIA_BASE（绝不长期缓存，404 自动刷新线路重试一次）。
func (a *Adapter) ResolveMediaBase(ctx context.Context, acc *config.Account, domainID string) (string, error) {
	apiBase := strings.TrimRight(acc.ActiveLineURL(), "/")
	if domainID == "" {
		domainID = acc.ActiveLineID()
	}
	if domainID == "" || domainID == "origin" || strings.HasPrefix(domainID, "http://") || strings.HasPrefix(domainID, "https://") {
		_, _ = a.SyncLines(ctx, acc)
		domainID = acc.ActiveLineID()
		apiBase = strings.TrimRight(acc.ActiveLineURL(), "/")
	}
	if domainID == "" {
		return apiBase, nil
	}
	mediaBase, err := a.client.ResolveDomain(ctx, apiBase, acc.Token, domainID)
	if err != nil {
		var ae *APIError
		if errorsAsAPI(err, &ae) && ae.Status == 404 {
			if _, serr := a.SyncLines(ctx, acc); serr == nil {
				if newID := acc.ActiveLineID(); newID != "" {
					if mb, err2 := a.client.ResolveDomain(ctx, acc.ActiveLineURL(), acc.Token, newID); err2 == nil {
						return mb, nil
					}
				}
			}
		}
		return apiBase, nil
	}
	return mediaBase, nil
}

func errorsAsAPI(err error, dst **APIError) bool {
	if ae, ok := err.(*APIError); ok {
		*dst = ae
		return true
	}
	return false
}
