package translate

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"linplayer/core/httpx"
	"linplayer/core/paths"
)

// 内置免费翻译（番号刮削标题/标签/片商日文→简体）：
// 主引擎微软 Edge 接口（无 token、JSON 数组批量、输出简体），
// 兜底谷歌 gtx 接口（单条）。串行限速防风控，译文按原文哈希落盘缓存，
// 引擎 429/失败自动切换并冷却；全失败返回原文，绝不丢数据。
// 不依赖用户服务器，服务器没了翻译照常工作。

const (
	freeMSEndpoint     = "https://edge.microsoft.com/translate/translatetext?to=zh-Hans&api-version=1.0"
	freeGoogleEndpoint = "https://translate.googleapis.com/translate_a/single"
	freeMinInterval    = 600 * time.Millisecond
	freeCooldown       = 5 * time.Minute
	freeGoogleMaxRunes = 800
	freeMSBatchMax     = 40
)

// FreeTranslator 免费翻译客户端（并发安全，内部串行）。
type FreeTranslator struct {
	HTTP           *http.Client
	MSEndpoint     string
	GoogleEndpoint string
	MinInterval    time.Duration
	CacheDir       string // 空 = paths.CacheDir()/translate-free；"-" 禁用落盘缓存

	mu             sync.Mutex
	lastCall       time.Time
	msCooldownTo   time.Time
	googCooldownTo time.Time
	mem            map[string]string
}

// NewFreeTranslator 创建默认配置的免费翻译客户端。
func NewFreeTranslator() *FreeTranslator {
	return &FreeTranslator{
		HTTP:           httpx.Client(),
		MSEndpoint:     freeMSEndpoint,
		GoogleEndpoint: freeGoogleEndpoint,
		MinInterval:    freeMinInterval,
	}
}

var (
	freeSharedMu sync.Mutex
	freeShared   *FreeTranslator
)

// SharedFree 全局共享实例（缓存与限速状态跨调用保留）。
func SharedFree() *FreeTranslator {
	freeSharedMu.Lock()
	defer freeSharedMu.Unlock()
	if freeShared == nil {
		freeShared = NewFreeTranslator()
	}
	return freeShared
}

// TranslateTexts 批量译成简体中文，与输入等长返回；单条失败保留原文。
// 全部引擎不可用时返回原文切片 + error（调用方静默降级即可）。
func (t *FreeTranslator) TranslateTexts(ctx context.Context, texts []string) ([]string, error) {
	out := make([]string, len(texts))
	copy(out, texts)
	if len(texts) == 0 {
		return out, nil
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.mem == nil {
		t.mem = map[string]string{}
	}

	// 缓存命中直接填，未命中收集待译（去重）。
	var pending []string
	pendingIdx := map[string][]int{}
	for i, s := range texts {
		s = strings.TrimSpace(s)
		if s == "" {
			continue
		}
		if v, ok := t.cacheGet(s); ok {
			out[i] = v
			continue
		}
		if _, seen := pendingIdx[s]; !seen {
			pending = append(pending, s)
		}
		pendingIdx[s] = append(pendingIdx[s], i)
	}
	if len(pending) == 0 {
		return out, nil
	}

	translated := map[string]string{}
	var lastErr error
	// 主引擎微软批量。
	if time.Now().After(t.msCooldownTo) {
		for start := 0; start < len(pending); start += freeMSBatchMax {
			end := min(start+freeMSBatchMax, len(pending))
			batch := pending[start:end]
			res, err := t.msBatch(ctx, batch)
			if err != nil {
				lastErr = err
				t.msCooldownTo = time.Now().Add(freeCooldown)
				break
			}
			for i, v := range res {
				if v != "" {
					translated[batch[i]] = v
				}
			}
		}
	}
	// 微软没译出的走谷歌单条兜底。
	if time.Now().After(t.googCooldownTo) {
		for _, s := range pending {
			if _, ok := translated[s]; ok {
				continue
			}
			if ctx.Err() != nil {
				return out, ctx.Err()
			}
			v, err := t.googleOne(ctx, s)
			if err != nil {
				lastErr = err
				t.googCooldownTo = time.Now().Add(freeCooldown)
				break
			}
			if v != "" {
				translated[s] = v
			}
		}
	}

	done := 0
	for s, v := range translated {
		t.cachePut(s, v)
		for _, i := range pendingIdx[s] {
			out[i] = v
			done++
		}
	}
	if done == 0 && lastErr != nil {
		return out, lastErr
	}
	return out, nil
}

// throttle 串行限速：两次网络请求至少间隔 MinInterval。
func (t *FreeTranslator) throttle(ctx context.Context) error {
	if t.MinInterval <= 0 {
		return nil
	}
	if wait := t.MinInterval - time.Since(t.lastCall); wait > 0 && !t.lastCall.IsZero() {
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(wait):
		}
	}
	t.lastCall = time.Now()
	return nil
}

func (t *FreeTranslator) httpClient() *http.Client {
	if t.HTTP != nil {
		return t.HTTP
	}
	return &http.Client{Timeout: 20 * time.Second}
}

// msBatch 微软 Edge 接口批量翻译。响应：
// [{"translations":[{"text":"译文","to":"zh-Hans"}]}]
func (t *FreeTranslator) msBatch(ctx context.Context, batch []string) ([]string, error) {
	if err := t.throttle(ctx); err != nil {
		return nil, err
	}
	raw, err := json.Marshal(batch)
	if err != nil {
		return nil, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, t.MSEndpoint, bytes.NewReader(raw))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36")
	resp, err := t.httpClient().Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("microsoft translate: HTTP %d", resp.StatusCode)
	}
	var parsed []struct {
		Translations []struct {
			Text string `json:"text"`
		} `json:"translations"`
	}
	if err := json.Unmarshal(body, &parsed); err != nil {
		return nil, fmt.Errorf("microsoft translate: %w", err)
	}
	if len(parsed) != len(batch) {
		return nil, fmt.Errorf("microsoft translate: got %d results for %d inputs", len(parsed), len(batch))
	}
	out := make([]string, len(batch))
	for i, p := range parsed {
		if len(p.Translations) > 0 {
			out[i] = strings.TrimSpace(p.Translations[0].Text)
		}
	}
	return out, nil
}

// googleOne 谷歌 gtx 接口单条翻译。响应：[[["译文","原文",...],...],...]
func (t *FreeTranslator) googleOne(ctx context.Context, s string) (string, error) {
	if err := t.throttle(ctx); err != nil {
		return "", err
	}
	if r := []rune(s); len(r) > freeGoogleMaxRunes {
		s = string(r[:freeGoogleMaxRunes])
	}
	q := url.Values{
		"client": {"gtx"}, "sl": {"auto"}, "tl": {"zh-CN"}, "dt": {"t"}, "q": {s},
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.GoogleEndpoint+"?"+q.Encode(), nil)
	if err != nil {
		return "", err
	}
	req.Header.Set("User-Agent", "Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36")
	resp, err := t.httpClient().Do(req)
	if err != nil {
		return "", err
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4<<20))
	if resp.StatusCode != http.StatusOK {
		return "", fmt.Errorf("google translate: HTTP %d", resp.StatusCode)
	}
	var parsed []any
	if err := json.Unmarshal(body, &parsed); err != nil {
		return "", fmt.Errorf("google translate: %w", err)
	}
	if len(parsed) == 0 {
		return "", fmt.Errorf("google translate: empty response")
	}
	segs, _ := parsed[0].([]any)
	var sb strings.Builder
	for _, seg := range segs {
		parts, _ := seg.([]any)
		if len(parts) > 0 {
			if txt, ok := parts[0].(string); ok {
				sb.WriteString(txt)
			}
		}
	}
	return strings.TrimSpace(sb.String()), nil
}

func freeCacheKey(s string) string {
	h := sha256.Sum256([]byte("zh-Hans|" + s))
	return hex.EncodeToString(h[:])
}

func (t *FreeTranslator) cacheDir() string {
	if t.CacheDir == "-" {
		return ""
	}
	if t.CacheDir != "" {
		return t.CacheDir
	}
	return filepath.Join(paths.CacheDir(), "translate-free")
}

func (t *FreeTranslator) cacheGet(s string) (string, bool) {
	key := freeCacheKey(s)
	if v, ok := t.mem[key]; ok {
		return v, true
	}
	dir := t.cacheDir()
	if dir == "" {
		return "", false
	}
	raw, err := os.ReadFile(filepath.Join(dir, key+".txt"))
	if err != nil {
		return "", false
	}
	v := strings.TrimSpace(string(raw))
	if v == "" {
		return "", false
	}
	t.mem[key] = v
	return v, true
}

func (t *FreeTranslator) cachePut(s, v string) {
	key := freeCacheKey(s)
	t.mem[key] = v
	dir := t.cacheDir()
	if dir == "" {
		return
	}
	if os.MkdirAll(dir, 0o755) != nil {
		return
	}
	tmp := filepath.Join(dir, key+".tmp")
	if os.WriteFile(tmp, []byte(v), 0o644) == nil {
		_ = os.Rename(tmp, filepath.Join(dir, key+".txt"))
	}
}
