package subtitles

// 搜索结果文件大小:多数源的接口不给大小(迅雷连 Content-Length 都不给),
// 对可直下的字幕文件并行探一次真实字节数(读完即弃,上限 5MiB),
// 结果按 URL 缓存。探不到就留 0,前端不显示。

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"time"

	"linplayer/core/secrets"
)

func (s *Service) probeSizes(ctx context.Context, hits []SubtitleHit) {
	// 只填已缓存的大小;未探的丢后台,不让搜索等它
	var pending []SubtitleHit
	for i := range hits {
		h := &hits[i]
		if h.SizeBytes > 0 || h.Action != ActionDownload || h.rawURL == "" {
			continue
		}
		s.sizeCacheMu.Lock()
		if s.sizeCache == nil {
			s.sizeCache = map[string]int64{}
		}
		if v, ok := s.sizeCache[h.rawURL]; ok {
			h.SizeBytes = v
			s.sizeCacheMu.Unlock()
			continue
		}
		s.sizeCacheMu.Unlock()
		pending = append(pending, *h)
	}
	if len(pending) > 0 {
		go s.probeSizesBlocking(context.Background(), pending)
	}
}

func (s *Service) probeSizesBlocking(ctx context.Context, hits []SubtitleHit) {
	type job struct{ idx int }
	var jobs []int
	for i := range hits {
		h := &hits[i]
		if h.SizeBytes > 0 || h.Action != ActionDownload || h.rawURL == "" {
			continue
		}
		// SubTitleCat 经中转逐个下载探大小太慢,跳过(大小不显示)
		if h.Source == SourceSubtitleCat {
			continue
		}
		if !strings.HasPrefix(h.rawURL, "http://") && !strings.HasPrefix(h.rawURL, "https://") {
			continue
		}
		// 只探直链字幕/压缩包,详情页类 URL(SubHD/Zimuku)探了也是 HTML 大小,没意义
		if !IsSubtitleExt(h.Ext) && DetectArchiveFormat(h.Title, nil) == "" {
			continue
		}
		s.sizeCacheMu.Lock()
		if s.sizeCache == nil {
			s.sizeCache = map[string]int64{}
		}
		if v, ok := s.sizeCache[h.rawURL]; ok {
			h.SizeBytes = v
			s.sizeCacheMu.Unlock()
			continue
		}
		s.sizeCacheMu.Unlock()
		jobs = append(jobs, i)
	}
	if len(jobs) == 0 {
		return
	}
	if len(jobs) > 16 {
		jobs = jobs[:16]
	}
	// 总时限:慢源别拖住整个搜索结果,探不到大小就不显示
	ctx, cancelAll := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancelAll()
	sem := make(chan struct{}, 16)
	var wg sync.WaitGroup
	for _, idx := range jobs {
		wg.Add(1)
		go func(idx int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			h := &hits[idx]
			pctx, cancel := context.WithTimeout(ctx, 3*time.Second)
			defer cancel()
			req, err := http.NewRequestWithContext(pctx, http.MethodGet, h.rawURL, nil)
			if err != nil {
				return
			}
			if h.referer != "" {
				req.Header.Set("Referer", h.referer)
			}
			if h.Source == SourceSubtitleCat && strings.Contains(h.rawURL, ":26560/stc/") {
				if tok := secrets.StcRelayToken(); tok != "" {
					req.Header.Set("Authorization", "Bearer "+tok)
				}
			}
			cli := s.apiClient
			if h.Source == SourceSubtitleCat && strings.Contains(h.rawURL, ":26560/stc/") {
				cli = s.relayClient
			}
			resp, err := cli.Do(req)
			if err != nil {
				return
			}
			defer resp.Body.Close()
			if resp.StatusCode < 200 || resp.StatusCode >= 300 {
				return
			}
			n, err := io.Copy(io.Discard, io.LimitReader(resp.Body, MaxSubtitleFileBytes+1))
			if err != nil || n == 0 || n > MaxSubtitleFileBytes {
				return
			}
			h.SizeBytes = n
			s.sizeCacheMu.Lock()
			if len(s.sizeCache) > 2000 {
				s.sizeCache = map[string]int64{}
			}
			s.sizeCache[h.rawURL] = n
			s.sizeCacheMu.Unlock()
		}(idx)
	}
	wg.Wait()
}
