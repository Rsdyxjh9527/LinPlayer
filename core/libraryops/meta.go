package libraryops

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"

	"linplayer/core/httpx"
	"linplayer/core/secrets"
)

// 服务器补缺：本地刮削缺评分/中文简介/中文标题时，向服务器库要
// （评分 JavDB、简介中文，服务器流水线已刮好）。服务器不可达返回
// error，调用方静默降级；服务器库无此番号返回 (nil, nil)。

// ServerMeta 服务器返回的一部番号片补缺数据。
type ServerMeta struct {
	Code     string   `json:"code"`
	Title    string   `json:"title"`
	Overview string   `json:"overview"`
	Rating   float64  `json:"rating"`
	Genres   []string `json:"genres"`
	Actors   []string `json:"actors"`
	Director string   `json:"director"`
	Studio   string   `json:"studio"`
}

// FetchServerMeta GET /del/meta?code=番号（Bearer 封存令牌、无 keepalive）。
func FetchServerMeta(ctx context.Context, code string) (*ServerMeta, error) {
	tok := secrets.DeleteToken()
	if tok == "" {
		return nil, fmt.Errorf("server meta: token not configured")
	}
	return fetchServerMeta(ctx, relayBase, tok, code)
}

func fetchServerMeta(ctx context.Context, base, tok, code string) (*ServerMeta, error) {
	u := base + "/meta?code=" + url.QueryEscape(strings.ToUpper(strings.TrimSpace(code)))
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return nil, err
	}
	req.Header.Set("Authorization", "Bearer "+tok)
	// 前门同 host:port 按路径分流，连接复用会打到错误后端，必须禁用。
	// 补缺是扫描中的顺带动作，超时短一点，服务器没了不拖住整轮扫描。
	client := &http.Client{Timeout: 8 * time.Second, Transport: httpx.NoKeepAliveTransport()}
	resp, err := client.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if resp.StatusCode == http.StatusNotFound {
		return nil, nil
	}
	if resp.StatusCode != http.StatusOK {
		return nil, fmt.Errorf("server meta: HTTP %d", resp.StatusCode)
	}
	var out struct {
		OK   bool        `json:"ok"`
		Meta *ServerMeta `json:"meta"`
	}
	if err := json.Unmarshal(raw, &out); err != nil || !out.OK || out.Meta == nil {
		return nil, fmt.Errorf("server meta: bad response")
	}
	return out.Meta, nil
}
