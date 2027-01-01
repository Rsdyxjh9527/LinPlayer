package libraryops

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"time"

	"linplayer/core/bus"
	"linplayer/core/httpx"
	"linplayer/core/secrets"
)

// relayBase 是 Altare 前门上自建媒体库运维中转的根路径(删除/新增共用同一令牌)。
const relayBase = "http://sg-sgp12.altare.global:26560/del"

// relayCall 调一次服务器中转并把 JSON 响应原样返回。
// unavailableMsg:构建未注入令牌时的提示(按功能区分文案);
// failPrefix:网络层失败时的前缀,如「删除请求失败」。
// body 为 nil 时不带请求体(GET 查询用)。
func relayCall(method, url string, body any, unavailableMsg, failPrefix string) (map[string]any, error) {
	tok := secrets.DeleteToken()
	if tok == "" {
		return nil, bus.NewErr(bus.EInvalid, "%s", unavailableMsg)
	}
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return nil, err
		}
		reader = bytes.NewReader(raw)
	}
	req, err := http.NewRequest(method, url, reader)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	// 前门同 host:port 按路径分流,连接复用会打到错误后端,必须禁用。
	client := &http.Client{Timeout: 60 * time.Second, Transport: httpx.NoKeepAliveTransport()}
	resp, err := client.Do(req)
	if err != nil {
		return nil, bus.NewErr(bus.EInvalid, "%s: %v", failPrefix, err)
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
