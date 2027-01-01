package libraryops

import (
	"context"
	"net/http"
	"net/url"
	"regexp"
	"strings"

	"linplayer/core/bus"
)

// 新增视频走同一服务器中转:磁力提交 115 离线下载,115 分享链接转存,
// 之后服务器自动刮削入库。App 拿 job id 轮询 addVideoStatus 看进度。

const addUnavailableMsg = "此构建未注入新增令牌,新增功能不可用"

var (
	// magnet:?xt=urn:btih:<40 位 hex 或 32 位 base32>(xt 不一定在最前面)
	magnetRe = regexp.MustCompile(`(?i)^magnet:\?[^#\s]*xt=urn:btih:[a-z0-9]{32,40}([&#].*)?$`)
	// 115 分享:115.com/s/<码>、115cdn.com/s/、anxia.com/s/、share.115.com/<码>,可带 ?password=
	share115Re = regexp.MustCompile(`(?i)^(https?://)?(www\.)?((115\.com|115cdn\.com|anxia\.com)/s/|share\.115\.com/)[A-Za-z0-9_-]+(\?\S*)?$`)
	// ed2k://|file|<文件名>|<大小>|<32位hex哈希>|/ (可带 h= 等附加段)
	ed2kRe = regexp.MustCompile(`(?i)^ed2k://\|file\|[^|]+\|\d+\|[a-f0-9]{32}\|(/.*)?$`)
)

// classifyLink 本地校验链接格式,返回 ("magnet"|"ed2k"|"share", 规范化后的链接, 是否合法)。
// 不合法的直接报错,不发请求——免得把垃圾链接打到服务器上。
func classifyLink(link string) (string, string, bool) {
	link = strings.TrimSpace(link)
	switch {
	case magnetRe.MatchString(link):
		return "magnet", link, true
	case ed2kRe.MatchString(link):
		return "ed2k", link, true
	case share115Re.MatchString(link):
		if !strings.Contains(link, "://") {
			link = "https://" + link
		}
		return "share", link, true
	}
	return "", "", false
}

type addRequest struct {
	Link string `json:"link"`
	Path string `json:"path,omitempty"`
}

// validSavePath 保存路径白名单:只能是日产系本身或其子目录,防路径穿越。
func validSavePath(path string) bool {
	path = strings.TrimSpace(path)
	if path == "" || path == "/日产系" {
		return true
	}
	if strings.Contains(path, "..") || strings.Contains(path, "\\") || strings.Contains(path, "//") {
		return false
	}
	return strings.HasPrefix(path, "/日产系/")
}

func cmdAddVideo(_ context.Context, _ int64, a map[string]any) (any, error) {
	link, _ := a["link"].(string)
	if _, normalized, ok := classifyLink(link); ok {
		link = normalized
	} else {
		return nil, bus.NewErr(bus.EInvalid, "无法识别的链接,请粘贴磁力、ed2k 链接或 115 分享链接")
	}
	path, _ := a["path"].(string)
	path = strings.TrimSpace(path)
	if !validSavePath(path) {
		return nil, bus.NewErr(bus.EInvalid, "保存路径不合法,只能选日产系内的文件夹")
	}
	return relayCall(http.MethodPost, relayBase+"/add", addRequest{Link: link, Path: path},
		addUnavailableMsg, "新增请求失败")
}

func cmdAddVideoStatus(_ context.Context, _ int64, a map[string]any) (any, error) {
	job, _ := a["job"].(string)
	job = strings.TrimSpace(job)
	if job == "" {
		return nil, bus.NewErr(bus.EInvalid, "缺少任务编号,无法查询进度")
	}
	return relayCall(http.MethodGet, relayBase+"/add/status?job="+url.QueryEscape(job), nil,
		addUnavailableMsg, "进度查询失败")
}

// cmdAddFolders 列日产系下可保存的文件夹(根目录+一级子目录),给新增弹窗选路径。
func cmdAddFolders(_ context.Context, _ int64, _ map[string]any) (any, error) {
	return relayCall(http.MethodGet, relayBase+"/add/folders", nil,
		addUnavailableMsg, "文件夹列表获取失败")
}
