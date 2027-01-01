// Package commands 是**唯一**的命令注册入口。
//
// ★★ 这个包存在的全部理由是防一类静默漂移。
//
// 之前 `lp_init`(core/ffi)和 `listcommands`(四方比对门禁用的)**各自列一遍**
// 要注册哪些模块。两边都是手写的清单,于是:
//
//	新模块只加进 lp_init  → 门禁少数一批,「Go 112/271」这个数字长期偏低,
//	                        看起来像还没做,实际做了
//	新模块只加进 listcommands → **更糟**:门禁说绿,而真正的应用里根本没有那条命令,
//	                        UI 调过去拿到 E_NOTFOUND
//
// 两种都不报错。收成一处之后,两边调的是同一个函数,漂移无处可生。
package commands

import (
	"net/http"

	"linplayer/core/account"
	"linplayer/core/aggregate"
	"linplayer/core/clouddrive"
	"linplayer/core/cloudsync"
	"linplayer/core/companion"
	"linplayer/core/datasource"
	"linplayer/core/download"
	"linplayer/core/emby"
	"linplayer/core/history"
	"linplayer/core/libraryops"
	"linplayer/core/localmedia"
	"linplayer/core/mihomo"
	"linplayer/core/player"
	"linplayer/core/plugin"
	"linplayer/core/prefs"
	"linplayer/core/ranking"
	"linplayer/core/sourcecmd"
	"linplayer/core/subtitles"
	lpsync "linplayer/core/sync"
	"linplayer/core/system"
	"linplayer/core/uhd"
)

// RegisterAll 注册全部命令。version 进 UA 与 system.info。
//
// ★ 只注册,不 bus.Init() —— 注册表和工作池是两件事。
// listcommands 那个小程序不需要后者。
func RegisterAll(version string) {
	system.RegisterCommands()
	player.RegisterCommands(version)
	emby.RegisterCommands(version)
	account.RegisterCommands(version)
	prefs.RegisterCommands(version)
	history.RegisterCommands()
	aggregate.RegisterCommands(version)
	ranking.RegisterCommands()
	sourcecmd.RegisterCommands()
	download.RegisterCommands()
	lpsync.RegisterCommands(version)
	cloudsync.RegisterCommands()
	companion.RegisterCommands()
	plugin.RegisterCommands()
	datasource.RegisterCommands(version)
	uhd.RegisterCommands()
	mihomo.RegisterCommands()
	localmedia.RegisterCommands()
	clouddrive.RegisterCommands()
	subtitles.RegisterCommands()
	libraryops.RegisterCommands()
	registerCloudMediaBridges()
	registerLocalImageRoots()
	registerJavImageOrigins()
	registerJavEnrichHooks()
}

// registerJavImageOrigins 登记番号刮削封面图源进图片通道白名单。
// ★ 不登记就是「数据有、图没有」：海报墙条目都在，封面全空白。
// JavBus 封面防盗链必须带站内 Referer；getav 封面在 static.worldstatic.com。
func registerJavImageOrigins() {
	javbusHdr := http.Header{
		"Referer":    {"https://www.javbus.com/"},
		"User-Agent": {"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"},
	}
	account.AllowImageOrigin("https://www.javbus.com", javbusHdr)
	// JavBus 封面实际图床子域（漏登记 = MIDV-236 真机封面空白）。
	account.AllowImageOrigin("https://pics.javbus.com", javbusHdr)
	// getav 封面图床带站内 Referer + 浏览器 UA，裸请求容易吃 403。
	getavHdr := http.Header{
		"Referer":    {"https://getav.co/"},
		"User-Agent": {"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/131.0 Safari/537.36"},
	}
	account.AllowImageOrigin("https://static.worldstatic.com", getavHdr)
	account.AllowImageOrigin("https://getav.co", getavHdr)
	account.AllowImageOrigin("https://getav.net", getavHdr)
	// AVIF 封面的 DMM JPG 替代源。
	account.AllowImageOrigin("https://pics.dmm.co.jp", http.Header{
		"Referer": {"https://www.dmm.co.jp/"},
	})
}
