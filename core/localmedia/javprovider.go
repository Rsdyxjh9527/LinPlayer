package localmedia

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"html"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"linplayer/core/fsx"
	"linplayer/core/httpx"
	"linplayer/core/paths"
)

// 番号元数据抓取（软件内本地刮削，服务器不可用时的自给自足方案）。
//
// 主源 getav.co 中文页：中文标题/演员/标签/片商/日期/时长/封面全有，
// Next.js 服务端渲染，JSON-LD VideoObject 是最稳解析点。但它有
// Cloudflare 频率风控（连打约 4 次 403、几分钟恢复），必须串行限速
// + 缓存 + 403 分钟级退避。补源 JavBus 直达页（搜索页有机器人验证，
// 只能直达）：日文标题/演员/标签/片商/日期，封面 JPG 兼容性好但
// 防盗链需带 Referer（图源白名单在 commands 层登记）。
// 封面以 JavBus JPG 为主、getav 图（多为 AVIF）兜底。
//
// 评分与剧照不在本地刮（用户定）：评分第三批从服务器拿、软件可改；
// 中文简介本地无稳妥源（MissAV 有盾），同样第三批服务器补缺。

// JavMeta 一部番号片的本地刮削元数据。
type JavMeta struct {
	Code          string   `json:"code"`
	Title         string   `json:"title"` // 中文优先，无则日文
	OriginalTitle string   `json:"original_title,omitempty"`
	Actors        []string `json:"actors,omitempty"`
	Director      string   `json:"director,omitempty"`
	Genres        []string `json:"genres,omitempty"`
	Studio        string   `json:"studio,omitempty"`
	PremiereDate  string   `json:"premiere_date,omitempty"` // YYYY-MM-DD
	RuntimeSecs   float64  `json:"runtime_secs,omitempty"`
	PosterURL     string   `json:"poster_url,omitempty"`
	Source        string   `json:"source,omitempty"` // getav | javbus | getav+javbus
	// PosterDMMChecked 已探过 DMM 替代封面（探不到也记，避免每轮扫描
	// 对非 DMM 系厂牌反复打 pics.dmm.co.jp）。
	PosterDMMChecked bool `json:"poster_dmm_checked,omitempty"`
}

// ErrJavNotFound 两站都查无此番号（或页面无元数据）。
var ErrJavNotFound = errors.New("localmedia: jav code not found on providers")

const (
	javCacheTTL      = 30 * 24 * time.Hour
	javNegativeTTL   = 24 * time.Hour
	javGetavInterval = 2500 * time.Millisecond
	javBusInterval   = 1000 * time.Millisecond
	javGetavCooldown = 3 * time.Minute
	// javIncompleteRetryTTL 未刮全（日文标题/封面不可用）缓存的重抓间隔：
	// getav 风控恢复后下轮扫描能升级中文，又不每轮打源站。
	javIncompleteRetryTTL = 10 * time.Minute
	javBrowserUA          = "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"
	javMaxBodyBytes       = 4 << 20
)

// JavProvider 番号元数据抓取器。网络请求全局串行（mu），天然防风控并发。
type JavProvider struct {
	GetavBase  string // 默认 https://getav.co
	JavBusBase string // 默认 https://www.javbus.com
	DMMBase    string // 默认 https://pics.dmm.co.jp（AVIF 封面的 JPG 替代源）
	HTTPClient *http.Client
	CacheDir   string
	// MinInterval 覆盖两站请求间隔（测试用 0）；负数表示用默认。
	MinInterval time.Duration

	mu              sync.Mutex
	mem             map[string]javCacheEntry
	lastGetav       time.Time
	lastJavBus      time.Time
	getavCooldownTo time.Time
}

type javCacheEntry struct {
	At       int64    `json:"at"`
	NotFound bool     `json:"not_found,omitempty"`
	Meta     *JavMeta `json:"meta,omitempty"`
}

// NewJavProvider 创建默认抓取器（httpx 客户端 + 磁盘缓存）。
func NewJavProvider() *JavProvider {
	return &JavProvider{
		GetavBase:   "https://getav.co",
		JavBusBase:  "https://www.javbus.com",
		DMMBase:     "https://pics.dmm.co.jp",
		CacheDir:    filepath.Join(paths.CacheDir(), "localmedia_jav"),
		MinInterval: -1,
		mem:         map[string]javCacheEntry{},
	}
}

func (p *JavProvider) client() *http.Client {
	if p.HTTPClient != nil {
		return p.HTTPClient
	}
	return httpx.Client()
}

func (p *JavProvider) interval(def time.Duration) time.Duration {
	if p.MinInterval >= 0 {
		return p.MinInterval
	}
	return def
}

// Fetch 按番号抓元数据：缓存命中且刮全直接返回；未刮全（JavBus 日文
// 标题/封面不可用）的缓存过 javIncompleteRetryTTL 后重抓升级，失败回退
// 缓存。getav 主源，缺字段/JPG 封面由 JavBus 补；getav 风控冷却期跳过
// 它只用 JavBus。两站都无返回 ErrJavNotFound；网络类失败返回普通
// error（调用方保留裸条目下次重试）。
func (p *JavProvider) Fetch(ctx context.Context, code string) (*JavMeta, error) {
	code = strings.ToUpper(strings.TrimSpace(code))
	if code == "" {
		return nil, ErrJavNotFound
	}
	p.mu.Lock()
	defer p.mu.Unlock()

	if ent, ok := p.cacheGet(code); ok {
		if ent.NotFound {
			return nil, ErrJavNotFound
		}
		if ent.Meta != nil {
			cp := *ent.Meta
			if javMetaUsable(&cp) || time.Since(time.Unix(ent.At, 0)) < javIncompleteRetryTTL {
				if p.maybeUpgradePoster(ctx, &cp) {
					p.cachePut(code, javCacheEntry{At: ent.At, Meta: &cp})
				}
				return &cp, nil
			}
			// 未刮全且缓存已旧：重抓升级（getav 恢复后标题变中文）；
			// 重抓失败不丢已有元数据，回退缓存。
			meta, err := p.fetchFresh(ctx, code)
			if err != nil || meta == nil {
				if p.maybeUpgradePoster(ctx, &cp) {
					p.cachePut(code, javCacheEntry{At: ent.At, Meta: &cp})
				}
				return &cp, nil
			}
			p.cachePut(code, javCacheEntry{At: time.Now().Unix(), Meta: meta})
			out := *meta
			return &out, nil
		}
	}

	meta, err := p.fetchFresh(ctx, code)
	if err != nil {
		return nil, err
	}
	p.cachePut(code, javCacheEntry{At: time.Now().Unix(), Meta: meta})
	cp := *meta
	return &cp, nil
}

// javMetaUsable 元数据是否刮全：封面可用（非空非 AVIF）且标题无假名
// （JavBus 日文标题算未刮全，待 getav 恢复升级中文）。
func javMetaUsable(m *JavMeta) bool {
	return m != nil && m.PosterURL != "" && !isAVIFURL(m.PosterURL) && !hasKana(m.Title)
}

// hasKana 标题含平假名/片假名即日文标题。
func hasKana(s string) bool {
	for _, r := range s {
		if (r >= 0x3040 && r <= 0x30FF) || (r >= 0x31F0 && r <= 0x31FF) {
			return true
		}
	}
	return false
}

// posterNeedsDMM 封面为空/非 JPG/JavBus 防盗链图时探 DMM 官方 JPG
// 替代（MIDV-236 真机：JavBus 封面空白，DMM 图实测存在）。
func posterNeedsDMM(u string) bool {
	if u == "" || !isJPEGURL(u) {
		return true
	}
	host := ""
	if parsed, err := url.Parse(u); err == nil {
		host = strings.ToLower(parsed.Hostname())
	}
	return host == "javbus.com" || strings.HasSuffix(host, ".javbus.com")
}

// maybeUpgradePoster 需要且未探过时探 DMM 替代；返回缓存是否需更新。
func (p *JavProvider) maybeUpgradePoster(ctx context.Context, meta *JavMeta) bool {
	if meta.PosterDMMChecked || !posterNeedsDMM(meta.PosterURL) {
		return false
	}
	meta.PosterDMMChecked = true
	p.upgradePosterToDMM(ctx, meta)
	return true
}

// fetchFresh 不查缓存真抓一轮（getav 主源 + JavBus 补缺 + DMM 封面替代）。
func (p *JavProvider) fetchFresh(ctx context.Context, code string) (*JavMeta, error) {
	var meta *JavMeta
	var getavErr error
	if time.Now().Before(p.getavCooldownTo) {
		getavErr = fmt.Errorf("getav cooling down after 403")
	} else {
		meta, getavErr = p.fetchGetav(ctx, code)
		if isHTTPStatus(getavErr, http.StatusForbidden) || isHTTPStatus(getavErr, http.StatusTooManyRequests) {
			p.getavCooldownTo = time.Now().Add(javGetavCooldown)
		}
	}

	// 需要 JavBus 的情况：getav 失败，或封面不是 JPG（AVIF 兼容差），
	// 或关键字段缺失。
	needBus := meta == nil || !isJPEGURL(meta.PosterURL) ||
		len(meta.Actors) == 0 || meta.Studio == "" || meta.PremiereDate == ""
	if needBus {
		bus, busErr := p.fetchJavBus(ctx, code)
		switch {
		case bus != nil && meta == nil:
			meta = bus
		case bus != nil:
			mergeJavMeta(meta, bus)
		case meta == nil:
			// 两站都失败：都查无此片才记负缓存，网络错误不缓存以便重试。
			if errors.Is(getavErr, ErrJavNotFound) && errors.Is(busErr, ErrJavNotFound) {
				p.cachePut(code, javCacheEntry{At: time.Now().Unix(), NotFound: true})
				return nil, ErrJavNotFound
			}
			if getavErr != nil && !errors.Is(getavErr, ErrJavNotFound) {
				return nil, getavErr
			}
			return nil, busErr
		}
	}

	// 封面为空/AVIF/JavBus 防盗链图：探 DMM 官方 JPG 替代，
	// 探到才换，探不到保留原封面（白名单已登记 JavBus 图床）。
	p.maybeUpgradePoster(ctx, meta)
	return meta, nil
}

// mergeJavMeta 用补源填主源缺失字段；封面优先 JPG。
func mergeJavMeta(dst, src *JavMeta) {
	if dst.OriginalTitle == "" {
		dst.OriginalTitle = src.Title
	}
	if len(dst.Actors) == 0 {
		dst.Actors = src.Actors
	}
	if dst.Director == "" {
		dst.Director = src.Director
	}
	if len(dst.Genres) == 0 {
		dst.Genres = src.Genres
	}
	if dst.Studio == "" {
		dst.Studio = src.Studio
	}
	if dst.PremiereDate == "" {
		dst.PremiereDate = src.PremiereDate
	}
	if dst.RuntimeSecs == 0 {
		dst.RuntimeSecs = src.RuntimeSecs
	}
	if src.PosterURL != "" && (dst.PosterURL == "" || (isJPEGURL(src.PosterURL) && !isJPEGURL(dst.PosterURL))) {
		dst.PosterURL = src.PosterURL
	}
	if dst.Source != "" && src.Source != "" && dst.Source != src.Source {
		dst.Source = dst.Source + "+" + src.Source
	}
}

func isAVIFURL(u string) bool {
	u = strings.ToLower(u)
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	return strings.HasSuffix(u, ".avif")
}

// dmmPosterURL 按番号推 DMM 官方封面地址：SSIS-573 →
// /digital/video/ssis00573/ssis00573pl.jpg。非 DMM 系厂牌会 404，
// 调用方必须实探确认后才采用。
func (p *JavProvider) dmmPosterURL(code string) string {
	letters, digits, ok := strings.Cut(code, "-")
	if !ok || letters == "" || digits == "" || strings.Contains(digits, "-") {
		return ""
	}
	for _, c := range digits {
		if c < '0' || c > '9' {
			return ""
		}
	}
	id := strings.ToLower(letters) + fmt.Sprintf("%05s", digits)
	base := p.DMMBase
	if base == "" {
		base = "https://pics.dmm.co.jp"
	}
	return base + "/digital/video/" + id + "/" + id + "pl.jpg"
}

// upgradePosterToDMM 探 DMM JPG 封面，200 且是 JPEG 才替换 PosterURL。
func (p *JavProvider) upgradePosterToDMM(ctx context.Context, meta *JavMeta) bool {
	u := p.dmmPosterURL(meta.Code)
	if u == "" {
		return false
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return false
	}
	req.Header.Set("User-Agent", javBrowserUA)
	req.Header.Set("Referer", "https://www.dmm.co.jp/")
	resp, err := p.client().Do(req)
	if err != nil {
		return false
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return false
	}
	head := make([]byte, 3)
	if _, err := io.ReadFull(resp.Body, head); err != nil {
		return false
	}
	if head[0] != 0xFF || head[1] != 0xD8 || head[2] != 0xFF {
		return false
	}
	meta.PosterURL = u
	return true
}

func isJPEGURL(u string) bool {
	u = strings.ToLower(u)
	if i := strings.IndexAny(u, "?#"); i >= 0 {
		u = u[:i]
	}
	return strings.HasSuffix(u, ".jpg") || strings.HasSuffix(u, ".jpeg")
}

type javHTTPError struct{ status int }

func (e *javHTTPError) Error() string { return fmt.Sprintf("http %d", e.status) }

func isHTTPStatus(err error, status int) bool {
	var he *javHTTPError
	return errors.As(err, &he) && he.status == status
}

// fetchPage 串行限速抓一页 HTML。last 记录上次请求时刻（调用方持 mu）。
func (p *JavProvider) fetchPage(ctx context.Context, rawURL string, last *time.Time, minGap time.Duration, headers map[string]string) ([]byte, error) {
	if gap := p.interval(minGap); gap > 0 && !last.IsZero() {
		if wait := gap - time.Since(*last); wait > 0 {
			select {
			case <-ctx.Done():
				return nil, ctx.Err()
			case <-time.After(wait):
			}
		}
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, rawURL, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("User-Agent", javBrowserUA)
	req.Header.Set("Accept", "text/html,application/xhtml+xml")
	req.Header.Set("Accept-Language", "zh-CN,zh;q=0.9,ja;q=0.8")
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	*last = time.Now()
	resp, err := p.client().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode == http.StatusNotFound {
		return nil, ErrJavNotFound
	}
	if resp.StatusCode != http.StatusOK {
		return nil, &javHTTPError{status: resp.StatusCode}
	}
	// JavBus 年龄验证/机器人验证会 302 到 driver-verify，httpx 跟随重定向后
	// 落在验证页——按查无处理，免得把验证页当详情解析。
	if resp.Request != nil && strings.Contains(resp.Request.URL.Path, "driver-verify") {
		return nil, ErrJavNotFound
	}
	return io.ReadAll(io.LimitReader(resp.Body, javMaxBodyBytes))
}

func (p *JavProvider) fetchGetav(ctx context.Context, code string) (*JavMeta, error) {
	u := strings.TrimRight(p.GetavBase, "/") + "/zh/videos/" + strings.ToLower(code)
	body, err := p.fetchPage(ctx, u, &p.lastGetav, javGetavInterval, nil)
	if err != nil {
		return nil, err
	}
	meta := parseGetavPage(body, code)
	if meta == nil {
		return nil, ErrJavNotFound
	}
	return meta, nil
}

func (p *JavProvider) fetchJavBus(ctx context.Context, code string) (*JavMeta, error) {
	u := strings.TrimRight(p.JavBusBase, "/") + "/" + url.PathEscape(code)
	body, err := p.fetchPage(ctx, u, &p.lastJavBus, javBusInterval, map[string]string{
		"Cookie":  "existmag=all",
		"Referer": strings.TrimRight(p.JavBusBase, "/") + "/",
	})
	if err != nil {
		return nil, err
	}
	meta := parseJavBusPage(body, code, p.JavBusBase)
	if meta == nil {
		return nil, ErrJavNotFound
	}
	return meta, nil
}

// ── getav 解析 ──────────────────────────────────────────────────────────────

var (
	reLDJSON      = regexp.MustCompile(`(?s)<script type="application/ld\+json">(.*?)</script>`)
	reHTMLTitle   = regexp.MustCompile(`(?is)<title>(.*?)</title>`)
	reReleaseDate = regexp.MustCompile(`发行日期\s*·\s*(\d{4}-\d{2}-\d{2})`)
	reBracketTag  = regexp.MustCompile(`^\s*\[[^\]]*\]\s*`)
)

type getavLDJSON struct {
	Type         string   `json:"@type"`
	Name         string   `json:"name"`
	Description  string   `json:"description"`
	ThumbnailURL string   `json:"thumbnailUrl"`
	Duration     string   `json:"duration"`
	Genre        []string `json:"genre"`
	Actor        []struct {
		Name string `json:"name"`
	} `json:"actor"`
	Director *struct {
		Name string `json:"name"`
	} `json:"director"`
	ProductionCompany *struct {
		Name string `json:"name"`
	} `json:"productionCompany"`
}

// parseGetavPage 解析 getav 中文详情页。无 JSON-LD VideoObject 返回 nil。
func parseGetavPage(body []byte, code string) *JavMeta {
	var ld *getavLDJSON
	for _, m := range reLDJSON.FindAllSubmatch(body, -1) {
		var cand getavLDJSON
		if json.Unmarshal(m[1], &cand) == nil && cand.Type == "VideoObject" {
			ld = &cand
			break
		}
	}
	if ld == nil || strings.TrimSpace(ld.Name) == "" {
		return nil
	}
	meta := &JavMeta{Code: code, Source: "getav", PosterURL: strings.TrimSpace(ld.ThumbnailURL)}
	for _, a := range ld.Actor {
		if n := strings.TrimSpace(a.Name); n != "" {
			meta.Actors = append(meta.Actors, n)
		}
	}
	meta.Title = cleanGetavTitle(ld.Name, code, meta.Actors)
	if meta.Title == "" {
		if m := reHTMLTitle.FindSubmatch(body); m != nil {
			meta.Title = cleanGetavTitle(html.UnescapeString(string(m[1])), code, meta.Actors)
		}
	}
	for _, g := range ld.Genre {
		if g = strings.TrimSpace(g); g != "" {
			meta.Genres = append(meta.Genres, g)
		}
	}
	if ld.Director != nil {
		meta.Director = strings.TrimSpace(ld.Director.Name)
	}
	if ld.ProductionCompany != nil {
		meta.Studio = normalizeStudio(ld.ProductionCompany.Name)
	}
	if m := reReleaseDate.FindStringSubmatch(ld.Description); m != nil {
		meta.PremiereDate = m[1]
	}
	meta.RuntimeSecs = parseISODuration(ld.Duration)
	return meta
}

// cleanGetavTitle 剥番号前缀、[无码] 等括号标记、站名后缀与尾随演员名。
// 例：「SSIS-573 [无码] 今天又让后辈… miru | GetAV」→「今天又让后辈…」
func cleanGetavTitle(title, code string, actors []string) string {
	t := strings.TrimSpace(html.UnescapeString(title))
	t = strings.TrimSuffix(t, "| GetAV")
	t = strings.TrimSpace(strings.TrimSuffix(t, "|GetAV"))
	if len(t) >= len(code) && strings.EqualFold(t[:len(code)], code) {
		t = strings.TrimSpace(t[len(code):])
	}
	for {
		nt := reBracketTag.ReplaceAllString(t, "")
		if nt == t {
			break
		}
		t = strings.TrimSpace(nt)
	}
	// getav 标题尾部常缀主演名，去掉与演员表一致的尾随名。
	for _, a := range actors {
		if a != "" && strings.HasSuffix(t, " "+a) {
			t = strings.TrimSpace(strings.TrimSuffix(t, " "+a))
		}
	}
	return strings.TrimSpace(t)
}

// normalizeStudio 片商名归一到通用名（与服务器库口径一致）。
func normalizeStudio(s string) string {
	s = strings.TrimSpace(s)
	switch strings.ToUpper(s) {
	case "S1 NO.1 STYLE", "エスワン":
		return "S1"
	case "ムーディーズ", "MOODYZ DIVA":
		return "MOODYZ"
	case "アイデアポケット":
		return "IDEA POCKET"
	case "プレステージ":
		return "PRESTIGE"
	case "マドンナ":
		return "Madonna"
	case "アタッカーズ":
		return "ATTACKERS"
	case "ワンズファクトリー":
		return "WANZ FACTORY"
	case "ケイ・エム・プロデュース":
		return "K.M.Produce"
	case "エスワン ナンバーワンスタイル":
		return "S1"
	}
	return s
}

// parseISODuration 解析 ISO8601 时长（PT2H29M54S）为秒。
func parseISODuration(s string) float64 {
	m := regexp.MustCompile(`^PT(?:(\d+)H)?(?:(\d+)M)?(?:(\d+)S)?$`).FindStringSubmatch(strings.TrimSpace(s))
	if m == nil {
		return 0
	}
	var total float64
	if m[1] != "" {
		h, _ := strconv.Atoi(m[1])
		total += float64(h) * 3600
	}
	if m[2] != "" {
		mi, _ := strconv.Atoi(m[2])
		total += float64(mi) * 60
	}
	if m[3] != "" {
		sec, _ := strconv.Atoi(m[3])
		total += float64(sec)
	}
	return total
}

// ── JavBus 解析 ─────────────────────────────────────────────────────────────

var (
	reJavBusH3     = regexp.MustCompile(`(?is)<h3>(.*?)</h3>`)
	reJavBusCover  = regexp.MustCompile(`(?is)class="bigImage"[^>]*href="([^"]+)"|class="bigImage"[^>]*>\s*<img[^>]+src="([^"]+)"`)
	reJavBusInfo   = regexp.MustCompile(`(?is)<span class="header">([^<]+)</span>\s*(?:<span[^>]*>([^<]*)</span>|<a[^>]*>([^<]*)</a>|([^<]+))`)
	reJavBusGenre  = regexp.MustCompile(`(?is)<a href="[^"]*/genre/[^"]*"[^>]*>([^<]+)</a>`)
	reJavBusStar   = regexp.MustCompile(`(?is)<a href="[^"]*/star/[^"]*"[^>]*>([^<]+)</a>`)
	reStripTags    = regexp.MustCompile(`(?s)<[^>]+>`)
	reJavBusLength = regexp.MustCompile(`(\d+)\s*(?:分鐘|分钟)`)
	reDateOnly     = regexp.MustCompile(`\d{4}-\d{2}-\d{2}`)
)

// parseJavBusPage 解析 JavBus 详情页。无标题返回 nil（验证页/查无）。
func parseJavBusPage(body []byte, code, base string) *JavMeta {
	s := string(body)
	m := reJavBusH3.FindStringSubmatch(s)
	if m == nil {
		return nil
	}
	title := strings.TrimSpace(html.UnescapeString(reStripTags.ReplaceAllString(m[1], "")))
	if len(title) >= len(code) && strings.EqualFold(title[:len(code)], code) {
		title = strings.TrimSpace(title[len(code):])
	}
	if title == "" {
		return nil
	}
	meta := &JavMeta{Code: code, Source: "javbus", Title: title}

	if cm := reJavBusCover.FindStringSubmatch(s); cm != nil {
		cover := cm[1]
		if cover == "" {
			cover = cm[2]
		}
		meta.PosterURL = absolutizeURL(base, html.UnescapeString(strings.TrimSpace(cover)))
	}
	for _, im := range reJavBusInfo.FindAllStringSubmatch(s, -1) {
		label := strings.TrimSpace(html.UnescapeString(im[1]))
		val := strings.TrimSpace(html.UnescapeString(im[2] + im[3] + im[4]))
		switch {
		case strings.Contains(label, "發行日期") || strings.Contains(label, "发行日期"):
			if d := reDateOnly.FindString(val); d != "" {
				meta.PremiereDate = d
			}
		case strings.Contains(label, "長度") || strings.Contains(label, "长度"):
			if lm := reJavBusLength.FindStringSubmatch(val); lm != nil {
				mins, _ := strconv.Atoi(lm[1])
				meta.RuntimeSecs = float64(mins) * 60
			}
		case strings.Contains(label, "導演") || strings.Contains(label, "导演"):
			meta.Director = val
		case strings.Contains(label, "製作商") || strings.Contains(label, "制作商"):
			meta.Studio = normalizeStudio(val)
		}
	}
	meta.Genres = dedupeStrings(extractLinkTexts(reJavBusGenre, s))
	meta.Actors = dedupeStrings(extractLinkTexts(reJavBusStar, s))
	return meta
}

func extractLinkTexts(re *regexp.Regexp, s string) []string {
	var out []string
	for _, m := range re.FindAllStringSubmatch(s, -1) {
		if t := strings.TrimSpace(html.UnescapeString(reStripTags.ReplaceAllString(m[1], ""))); t != "" {
			out = append(out, t)
		}
	}
	return out
}

func dedupeStrings(in []string) []string {
	seen := map[string]bool{}
	out := in[:0]
	for _, s := range in {
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	return out
}

func absolutizeURL(base, u string) string {
	if u == "" || strings.HasPrefix(u, "http://") || strings.HasPrefix(u, "https://") {
		return u
	}
	b, err := url.Parse(strings.TrimRight(base, "/") + "/")
	if err != nil {
		return u
	}
	ref, err := url.Parse(u)
	if err != nil {
		return u
	}
	return b.ResolveReference(ref).String()
}

// ── 缓存 ────────────────────────────────────────────────────────────────────

func (p *JavProvider) cacheGet(code string) (javCacheEntry, bool) {
	now := time.Now().Unix()
	if ent, ok := p.mem[code]; ok && cacheFresh(ent, now) {
		return ent, true
	}
	if p.CacheDir == "" {
		return javCacheEntry{}, false
	}
	raw, err := os.ReadFile(filepath.Join(p.CacheDir, code+".json"))
	if err != nil {
		return javCacheEntry{}, false
	}
	var ent javCacheEntry
	if json.Unmarshal(raw, &ent) != nil || !cacheFresh(ent, now) {
		return javCacheEntry{}, false
	}
	p.mem[code] = ent
	return ent, true
}

func cacheFresh(ent javCacheEntry, now int64) bool {
	ttl := int64(javCacheTTL / time.Second)
	if ent.NotFound {
		ttl = int64(javNegativeTTL / time.Second)
	}
	return ent.At > 0 && now-ent.At < ttl
}

func (p *JavProvider) cachePut(code string, ent javCacheEntry) {
	if p.mem == nil {
		p.mem = map[string]javCacheEntry{}
	}
	p.mem[code] = ent
	if p.CacheDir == "" {
		return
	}
	if err := os.MkdirAll(p.CacheDir, 0o755); err != nil {
		return
	}
	raw, err := json.Marshal(ent)
	if err != nil {
		return
	}
	_ = fsx.WriteFileAtomic(filepath.Join(p.CacheDir, code+".json"), raw, 0o644)
}
