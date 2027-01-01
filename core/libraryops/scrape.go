package libraryops

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"linplayer/core/bus"
)

// 服务器刮削走同一中转:立即刮削 = 服务器立即跑 auto_scrape 全流程
// (MetaTube 刮削、中文标题/评分/简介/剧照/女优建夹/115 改名/合集封面);
// 单部重刮 = 服务器先备份该番号旧元数据再跑全流程重刮,失败自动恢复。
// 两者都是异步 job,App 拿 job id 轮询 scrapeStatus 看进度与结果摘要。

const scrapeUnavailableMsg = "此构建未注入运维令牌,服务器刮削功能不可用"

// 与服务器中转 CODE_RE 一致:普通番号或 FC2-PPV 长番号。
var scrapeCodeRe = regexp.MustCompile(`^[A-Z]{2,10}-\d{2,5}$|^FC2-PPV-\d{5,}$`)

// normalizeScrapeCode 规范化并校验番号,返回 (大写番号, 是否合法)。
func normalizeScrapeCode(code string) (string, bool) {
	code = strings.ToUpper(strings.TrimSpace(code))
	return code, scrapeCodeRe.MatchString(code)
}

func cmdScrapeNow(_ context.Context, _ int64, _ map[string]any) (any, error) {
	return relayCall(http.MethodPost, relayBase+"/scrape", map[string]any{},
		scrapeUnavailableMsg, "刮削请求失败")
}

type rescrapeRequest struct {
	Code string `json:"code"`
}

func cmdRescrape(_ context.Context, _ int64, a map[string]any) (any, error) {
	raw, _ := a["code"].(string)
	code, ok := normalizeScrapeCode(raw)
	if !ok {
		return nil, bus.NewErr(bus.EInvalid, "没有有效番号,无法重新刮削")
	}
	return relayCall(http.MethodPost, relayBase+"/rescrape", rescrapeRequest{Code: code},
		scrapeUnavailableMsg, "重新刮削请求失败")
}

func cmdScrapeStatus(_ context.Context, _ int64, a map[string]any) (any, error) {
	job, _ := a["job"].(string)
	job = strings.TrimSpace(job)
	if job == "" {
		return nil, bus.NewErr(bus.EInvalid, "缺少任务编号,无法查询刮削进度")
	}
	return relayCall(http.MethodGet, relayBase+"/scrape/status?job="+url.QueryEscape(job), nil,
		scrapeUnavailableMsg, "刮削进度查询失败")
}
