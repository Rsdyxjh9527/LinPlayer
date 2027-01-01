// Package libraryops 是自建媒体库的运维操作(删除视频、新增视频)。
// 都走 Altare 服务器中转:删除是 115 原文件进回收站 + organized/input 副本清理 +
// Emby 刷新;新增是磁力离线下载 / 115 分享转存后自动刮削入库。
package libraryops

import (
	"context"
	"net/http"
	"strings"

	"linplayer/core/bus"
)

func RegisterCommands() {
	bus.Register("library.deleteVideo", cmdDeleteVideo)
	bus.Register("library.addVideo", cmdAddVideo)
	bus.Register("library.addVideoStatus", cmdAddVideoStatus)
	bus.Register("library.addFolders", cmdAddFolders)
	bus.Register("library.scrapeNow", cmdScrapeNow)
	bus.Register("library.rescrape", cmdRescrape)
	bus.Register("library.scrapeStatus", cmdScrapeStatus)
}

type deleteRequest struct {
	Code string `json:"code"`
	Is4K bool   `json:"is4k"`
}

func cmdDeleteVideo(_ context.Context, _ int64, a map[string]any) (any, error) {
	code, _ := a["code"].(string)
	code = strings.ToUpper(strings.TrimSpace(code))
	is4k, _ := a["is4k"].(bool)
	if code == "" {
		return nil, bus.NewErr(bus.EInvalid, "没有番号,无法删除")
	}
	return relayCall(http.MethodPost, relayBase+"/delete", deleteRequest{Code: code, Is4K: is4k},
		"此构建未注入删除令牌,删除功能不可用", "删除请求失败")
}
