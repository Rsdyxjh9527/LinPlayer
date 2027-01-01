package commands

import (
	"context"
	"fmt"
	"sync"
	"time"

	"linplayer/core/libraryops"
	"linplayer/core/localmedia"
	"linplayer/core/translate"
)

// 番号刮削补全装配：localmedia（L1）不能依赖 translate（L2）与
// libraryops（带封存令牌），由 commands 层把内置翻译与服务器补缺
// 注入扫描器。服务器补缺带熔断：一次失败后 10 分钟内直接报错降级，
// 避免服务器没了时整轮扫描逐部等超时。
func registerJavEnrichHooks() {
	scanner := localmedia.DefaultScanner()
	scanner.TranslateTexts = translate.SharedFree().TranslateTexts

	var mu sync.Mutex
	var downUntil time.Time
	scanner.ServerMeta = func(ctx context.Context, code string) (*localmedia.ServerJavMeta, error) {
		mu.Lock()
		down := time.Now().Before(downUntil)
		mu.Unlock()
		if down {
			return nil, fmt.Errorf("server meta: circuit open")
		}
		meta, err := libraryops.FetchServerMeta(ctx, code)
		if err != nil {
			mu.Lock()
			downUntil = time.Now().Add(10 * time.Minute)
			mu.Unlock()
			return nil, err
		}
		if meta == nil {
			return nil, nil
		}
		return &localmedia.ServerJavMeta{
			Code:     meta.Code,
			Title:    meta.Title,
			Overview: meta.Overview,
			Rating:   meta.Rating,
			Genres:   meta.Genres,
			Actors:   meta.Actors,
			Director: meta.Director,
			Studio:   meta.Studio,
		}, nil
	}
}
