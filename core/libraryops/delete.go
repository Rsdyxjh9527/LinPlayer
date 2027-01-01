// Package libraryops 是自建媒体库的运维操作(目前只有删除视频)。
// 删除走 Altare 服务器中转:115 原文件进回收站 + organized/input 副本清理 + Emby 刷新。
package libraryops

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"linplayer/core/bus"
	"linplayer/core/httpx"
	"linplayer/core/secrets"
)

const deleteRelayURL = "http://sg-sgp12.altare.global:26560/del/delete"

func RegisterCommands() {
	bus.Register("library.deleteVideo", cmdDeleteVideo)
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
	tok := secrets.DeleteToken()
	if tok == "" {
		return nil, bus.NewErr(bus.EInvalid, "此构建未注入删除令牌,删除功能不可用")
	}
	body, _ := json.Marshal(deleteRequest{Code: code, Is4K: is4k})
	req, err := http.NewRequest(http.MethodPost, deleteRelayURL, bytes.NewReader(body))
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	req.Header.Set("Content-Type", "application/json")
	// 前门同 host:port 按路径分流,连接复用会打到错误后端,必须禁用。
	client := &http.Client{Timeout: 60 * time.Second, Transport: httpx.NoKeepAliveTransport()}
	resp, err := client.Do(req)
	if err != nil {
		return nil, bus.NewErr(bus.EInvalid, "删除请求失败: %v", err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	var out map[string]any
	_ = json.Unmarshal(raw, &out)
	if resp.StatusCode != http.StatusOK || out["ok"] != true {
		msg, _ := out["error"].(string)
		if msg == "" {
			msg = fmt.Sprintf("服务器返回 %d", resp.StatusCode)
		}
		return nil, bus.NewErr(bus.EInvalid, "%s", msg)
	}
	return out, nil
}
