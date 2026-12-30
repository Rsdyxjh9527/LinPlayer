package subtitles

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"strings"
	"sync"
	"time"

	"linplayer/core/secrets"
)

// SubTitleCat 字幕源:subtitlecat.com 网页搜索 + 详情页多语种字幕文件。
// 中文字幕多为机翻(zh-CN / zh-TW),展开时只保留中文,没有中文才返回全部语种。

const defaultSubtitleCatBase = "https://subtitlecat.com"

// 中转基址:subtitlecat.com 在部分网络直连不了,经自有服务器中转
// (只放行该站搜索/详情/字幕文件,Bearer 鉴权)。构建带令牌才启用。
const subtitleCatRelayBase = "http://sg-sgp12.altare.global:26560/stc"

var (
	reSubtitleCatEntry = regexp.MustCompile(`(?is)<a[^>]+href=["']((?:https?://(?:www\.)?subtitlecat\.com)?/?subs/[^"']+\.html)["'][^>]*>(.*?)</a>`)
	reSubtitleCatFile  = regexp.MustCompile(`(?is)<a[^>]+href=["']((?:https?://(?:www\.)?subtitlecat\.com)?/?subs/[^"']+\.(?:srt|ass|ssa|vtt|sub))["'][^>]*>`)
)

func (s *Service) subtitleCatBase() string {
	if s.subtitleCatBaseOverride != "" {
		return strings.TrimRight(s.subtitleCatBaseOverride, "/")
	}
	if secrets.StcRelayToken() != "" {
		return subtitleCatRelayBase
	}
	return defaultSubtitleCatBase
}

func (s *Service) subtitleCatClient() *http.Client {
	if secrets.StcRelayToken() != "" && s.subtitleCatBaseOverride == "" {
		return s.relayClient
	}
	return s.apiClient
}

func subtitleCatHeaders() http.Header {
	h := subHDBrowserHeaders(defaultSubtitleCatBase)
	if tok := secrets.StcRelayToken(); tok != "" {
		h.Set("Authorization", "Bearer "+tok)
	}
	return h
}

func (s *Service) resolveSubtitleCatURL(raw string) (string, bool) {
	base, err := url.Parse(s.subtitleCatBase() + "/")
	if err != nil {
		return "", false
	}
	u, err := base.Parse(raw)
	if err != nil || u.User != nil {
		return "", false
	}
	host := strings.ToLower(u.Hostname())
	if s.subtitleCatBaseOverride == "" && host != "subtitlecat.com" && host != "www.subtitlecat.com" {
		// 中转基址的相对链接解析后落在中转主机上,放行它
		if !(secrets.StcRelayToken() != "" && u.Scheme+"://"+u.Host == "http://sg-sgp12.altare.global:26560" && strings.HasPrefix(u.Path, "/stc/subs/")) {
			return "", false
		}
		return u.String(), true
	}
	if u.Scheme != "https" && s.subtitleCatBaseOverride == "" {
		return "", false
	}
	return u.String(), true
}

func (s *Service) searchSubtitleCat(ctx context.Context, query string) ([]SubtitleHit, error) {
	q := strings.TrimSpace(query)
	if q == "" {
		return nil, errors.New("请填写有效片名")
	}
	target := s.subtitleCatBase() + "/index.php?search=" + url.QueryEscape(q)
	body, status, err := s.httpGetBytes(ctx, s.subtitleCatClient(), target, subtitleCatHeaders(), 4*1024*1024)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("SubTitleCat 搜索失败 (HTTP %d)", status)
	}
	hits := s.parseSubtitleCatSearch(string(body), q, target)
	// 像迅雷一样一步到位:搜索时就把详情页展开成可直接下载的中文条目,
	// 不用用户再点「展开」。展开失败的保留原条目可手动展开。
	const maxExpand = 8
	out := make([]SubtitleHit, len(hits))
	copy(out, hits)
	var wg sync.WaitGroup
	sem := make(chan struct{}, 4)
	for i := range hits {
		if i >= maxExpand {
			break
		}
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			children, err := s.expandSubtitleCat(ctx, hits[i])
			if err == nil && len(children) > 0 {
				out[i] = children[0] // 简中优先(展开已排序)
			}
		}(i)
	}
	wg.Wait()
	return out, nil
}

func (s *Service) parseSubtitleCatSearch(page, query, referer string) []SubtitleHit {
	var hits []SubtitleHit
	seen := make(map[string]bool)
	qNorm := normKey(query)
	for _, m := range reSubtitleCatEntry.FindAllStringSubmatch(page, -1) {
		href, ok := s.resolveSubtitleCatURL(m[1])
		if !ok || seen[href] {
			continue
		}
		title := stripHTMLText(m[2])
		if title == "" {
			continue
		}
		// 搜索页会混入无关推荐,只留标题与搜索词相关(去分隔符后包含)的条目
		if qNorm != "" && !strings.Contains(normKey(title), qNorm) {
			continue
		}
		seen[href] = true
		hits = append(hits, SubtitleHit{
			Source:  SourceSubtitleCat,
			Title:   title,
			Ext:     "expand",
			Action:  ActionExpand,
			Group:   "SubTitleCat",
			rawURL:  href,
			referer: referer,
		})
		if len(hits) >= 30 {
			break
		}
	}
	return hits
}

func subtitleCatLang(fileName string) (label string, isChinese bool) {
	stem := strings.ToLower(fileName)
	if dot := strings.LastIndexByte(stem, '.'); dot > 0 {
		stem = stem[:dot]
	}
	// 文件名带 -ar/-bg 等语种后缀时以后缀为准,别被名字里的 Chinese 误导
	if i := strings.LastIndexByte(stem, '-'); i >= 0 {
		suf := stem[i+1:]
		if len(suf) == 2 && suf != "zh" && suf != "cn" && suf != "tw" && suf != "hk" {
			switch suf {
			case "en":
				return "英语", false
			case "ja":
				return "日语", false
			case "ko":
				return "韩语", false
			default:
				return suf, false
			}
		}
	}
	switch {
	case strings.HasSuffix(stem, "-zh-cn") || strings.HasSuffix(stem, "-zh") || strings.Contains(stem, "chinese"):
		return "简中", true
	case strings.HasSuffix(stem, "-zh-tw") || strings.HasSuffix(stem, "-zh-hk"):
		return "繁中", true
	case strings.HasSuffix(stem, "-en"):
		return "英语", false
	case strings.HasSuffix(stem, "-ja"):
		return "日语", false
	case strings.HasSuffix(stem, "-ko"):
		return "韩语", false
	}
	if i := strings.LastIndexByte(stem, '-'); i >= 0 && len(stem)-i <= 6 {
		return stem[i+1:], false
	}
	return "", false
}

var stcExpandCache sync.Map // url -> {at, hits}

type stcCacheEntry struct {
	at   time.Time
	hits []SubtitleHit
}

func (s *Service) expandSubtitleCat(ctx context.Context, hit SubtitleHit) ([]SubtitleHit, error) {
	target := hit.rawURL
	if target == "" {
		return nil, errors.New("缺少 SubTitleCat 详情页地址")
	}
	if v, ok := stcExpandCache.Load(target); ok {
		if e := v.(stcCacheEntry); time.Since(e.at) < 10*time.Minute {
			return e.hits, nil
		}
	}
	body, status, err := s.httpGetBytes(ctx, s.subtitleCatClient(), target, subtitleCatHeaders(), 4*1024*1024)
	if err != nil {
		return nil, err
	}
	if status < 200 || status >= 300 {
		return nil, fmt.Errorf("SubTitleCat 详情页请求失败 (HTTP %d)", status)
	}
	children := s.parseSubtitleCatDetail(string(body), hit, target)
	stcExpandCache.Store(target, stcCacheEntry{at: time.Now(), hits: children})
	return children, nil
}

func (s *Service) parseSubtitleCatDetail(page string, hit SubtitleHit, referer string) []SubtitleHit {
	var all, chinese []SubtitleHit
	seen := make(map[string]bool)
	for _, m := range reSubtitleCatFile.FindAllStringSubmatch(page, -1) {
		href, ok := s.resolveSubtitleCatURL(m[1])
		if !ok || seen[href] {
			continue
		}
		seen[href] = true
		u, err := url.Parse(href)
		if err != nil {
			continue
		}
		name, _ := url.PathUnescape(path.Base(u.Path))
		if name == "" || name == "." || name == "/" {
			continue
		}
		lang, isZh := subtitleCatLang(name)
		child := SubtitleHit{
			Source:   SourceSubtitleCat,
			Title:    name,
			Lang:     lang,
			Ext:      DetectSubtitleExt(name, nil),
			Action:   ActionDownload,
			Group:    "SubTitleCat",
			rawURL:   href,
			referer:  referer,
			season:   hit.season,
			episode:  hit.episode,
			titles:   hit.titles,
			fileName: hit.fileName,
		}
		if child.Ext == "" {
			child.Ext = "srt"
		}
		all = append(all, child)
		if isZh {
			chinese = append(chinese, child)
		}
	}
	// 有中文字幕就只给中文(简中在前),没有才退回全部语种
	if len(chinese) > 0 {
		var ordered []SubtitleHit
		for _, h := range chinese {
			if h.Lang == "简中" {
				ordered = append(ordered, h)
			}
		}
		for _, h := range chinese {
			if h.Lang != "简中" {
				ordered = append(ordered, h)
			}
		}
		return ordered
	}
	return all
}
