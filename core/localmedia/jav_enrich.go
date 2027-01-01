package localmedia

import (
	"context"
	"strings"
	"time"
)

// 番号条目补全（第三批）：本地刮完后，缺评分/中文简介/中文标题的
// 向服务器补（评分 JavDB、简介中文，服务器库已有）；标题/标签/片商
// 仍含假名或繁体的走内置翻译转简体。两个能力都经 ScanManager 钩子
// 注入（translate 是 L2、libraryops 带令牌，localmedia 是 L1 不能
// 反向依赖，commands 层装配）。服务器不可达/翻译失败一律静默降级，
// 保留本地数据；手动评分永不被覆盖；补到的数据落本地索引，
// 服务器没了也还在。

// ServerJavMeta 服务器库里一部番号片的补缺元数据。
type ServerJavMeta struct {
	Code     string
	Title    string // 中文标题（可能带番号前缀，应用时剥掉）
	Overview string
	Rating   float64
	Genres   []string
	Actors   []string
	Director string
	Studio   string
}

// serverMetaRetryTTL 服务器补缺查过（无论查到没）后多久才再查，
// 避免服务器缺简介的片子每轮扫描都打一遍。
const serverMetaRetryTTL = 24 * time.Hour

// enrichJavItem 对已入库条目做服务器补缺 + 翻译升级。网络调用在
// 索引锁外；失败静默（不返回错误，不影响扫描结果）。
func (m *ScanManager) enrichJavItem(ctx context.Context, serverID, itemID, code string) {
	var snap *MovieItem
	m.Store.WithReadIndex(serverID, func(idx *MediaIndex) {
		if mov := idx.Movies[itemID]; mov != nil {
			cp := *mov
			snap = &cp
		}
	})
	if snap == nil {
		return
	}

	// 1) 服务器补缺：缺评分（非手动）/简介/中文标题时查。
	var serverMeta *ServerJavMeta
	serverChecked := false
	needServer := (snap.Rating == 0 && !snap.ManualRating) || snap.Overview == "" || hasKana(snap.Title)
	if needServer && m.ServerMeta != nil &&
		time.Since(time.Unix(snap.ServerMetaCheckedAt, 0)) > serverMetaRetryTTL {
		meta, err := m.ServerMeta(ctx, code)
		if err == nil {
			serverMeta = meta // nil = 服务器库里没有，也算查过
			serverChecked = true
		}
		// err = 服务器不可达：静默降级，不记查过，下轮再试
		//（commands 层熔断避免整轮扫描逐部超时）。
	}

	// 2) 翻译升级：先在内存里应用服务器数据，再看还剩哪些字段要译，
	//    保证服务器中文标题优先于翻译结果、getav 中文标题不被动。
	work := *snap
	if serverMeta != nil {
		applyServerMeta(&work, serverMeta)
	}
	translated := m.translateJavFields(ctx, &work)

	if serverMeta == nil && !serverChecked && !translated {
		return
	}
	now := time.Now().Unix()
	m.Store.MutateIndex(serverID, func(idx *MediaIndex) {
		mov := idx.Movies[itemID]
		if mov == nil {
			return
		}
		if serverMeta != nil {
			applyServerMeta(mov, serverMeta)
		}
		if translated {
			// 只回写翻译动过的字段，避免覆盖并发更新。
			mov.Title = work.Title
			mov.Genres = work.Genres
			mov.Tags = work.Tags
			mov.Studios = work.Studios
		}
		if serverChecked {
			mov.ServerMetaCheckedAt = now
		}
		mov.UpdatedAt = now
	})
}

// applyServerMeta 服务器数据补进条目：只补缺失/日文的，
// 手动评分绝不覆盖，已有中文标题/标签不动。
func applyServerMeta(movie *MovieItem, sm *ServerJavMeta) {
	if sm.Rating > 0 && !movie.ManualRating {
		movie.Rating = sm.Rating
	}
	if movie.Overview == "" && sm.Overview != "" {
		movie.Overview = sm.Overview
	}
	if hasKana(movie.Title) && sm.Title != "" && !hasKana(sm.Title) {
		body := stripCodePrefix(sm.Title, movie.Code)
		if body != "" {
			movie.Title = "【" + movie.Code + "】" + body
		}
	}
	if len(sm.Genres) > 0 && (len(movie.Genres) == 0 || anyNeedsTranslate(movie.Genres)) {
		movie.Genres = sm.Genres
		movie.Tags = sm.Genres
	}
	if sm.Studio != "" && (len(movie.Studios) == 0 || needsTranslate(movie.Studios[0].Name)) {
		movie.Studios = []StudioInfo{{Name: normalizeStudio(sm.Studio)}}
	}
	hasActor := false
	for _, p := range movie.People {
		if p.Type == "Actor" {
			hasActor = true
		}
	}
	if !hasActor && len(sm.Actors) > 0 {
		people := make([]PersonCredit, 0, len(sm.Actors)+1)
		if sm.Director != "" {
			people = append(people, PersonCredit{Name: sm.Director, Type: "Director"})
		}
		for _, a := range sm.Actors {
			people = append(people, PersonCredit{Name: a, Type: "Actor"})
		}
		movie.People = people
	}
}

// translateJavFields 标题/标签/片商含假名或繁体时批量译简体。
// 演员名保留原名不译；片商已知映射优先。返回是否改动。
func (m *ScanManager) translateJavFields(ctx context.Context, movie *MovieItem) bool {
	changed := false
	// 片商映射先行（ムーディーズ→MOODYZ 等），映射后通常无需翻译。
	if len(movie.Studios) > 0 {
		if mapped := normalizeStudio(movie.Studios[0].Name); mapped != movie.Studios[0].Name {
			movie.Studios[0].Name = mapped
			changed = true
		}
	}
	if m.TranslateTexts == nil {
		return changed
	}

	type slot struct {
		text  string
		apply func(string)
	}
	var slots []slot
	body := stripCodePrefix(movie.Title, movie.Code)
	if needsTranslate(body) {
		slots = append(slots, slot{body, func(v string) {
			movie.Title = "【" + movie.Code + "】" + v
		}})
	}
	for i, g := range movie.Genres {
		if needsTranslate(g) {
			i := i
			slots = append(slots, slot{g, func(v string) { movie.Genres[i] = v }})
		}
	}
	if len(movie.Studios) > 0 && needsTranslate(movie.Studios[0].Name) {
		slots = append(slots, slot{movie.Studios[0].Name, func(v string) {
			movie.Studios[0].Name = v
		}})
	}
	if len(slots) == 0 {
		return changed
	}
	texts := make([]string, len(slots))
	for i, s := range slots {
		texts[i] = s.text
	}
	out, err := m.TranslateTexts(ctx, texts)
	if err != nil || len(out) != len(texts) {
		return changed // 翻译不可用静默降级，保留原文下轮再试
	}
	for i, s := range slots {
		if out[i] != "" && out[i] != s.text && !hasKana(out[i]) {
			s.apply(out[i])
			changed = true
		}
	}
	if changed {
		movie.Tags = movie.Genres
	}
	return changed
}

// stripCodePrefix 剥标题的【番号】/番号前缀，返回标题本体。
func stripCodePrefix(title, code string) string {
	t := strings.TrimSpace(title)
	t = strings.TrimPrefix(t, "【"+code+"】")
	t = strings.TrimSpace(t)
	if len(t) >= len(code) && strings.EqualFold(t[:len(code)], code) {
		t = strings.TrimSpace(strings.TrimPrefix(t[len(code):], " "))
	}
	return t
}

// needsTranslate 含假名（日文）或繁体字时需要译简体。
func needsTranslate(s string) bool {
	return hasKana(s) || hasTraditional(s)
}

func anyNeedsTranslate(list []string) bool {
	for _, s := range list {
		if needsTranslate(s) {
			return true
		}
	}
	return false
}

// 繁体独有常用字（简体里不存在或字形不同），命中即判繁体。
// 标签类短词够用；误判代价只是多译一次（译文不变）。
const traditionalChars = "體這裡麼們國萬與東車馬龍門開關時間問題點過還進遠運邊達選適當應將專屬類別" +
	"畫圖書館長髮後裏頭臉愛戀變態盜竊獨佔單雙對稱標籤簡繁譯語話說讀寫聽見觀覺" +
	"觸碰壓強熱濕乾髒亂齊歷縮繼斷絕緣線紅綠藍黃銀鐵銅鋼員廠場廣慶廈廳廚衛臥" +
	"陽陰階層樓牆窗簾燈燭煙霧雲風電雷嬸嫂媳婦孫兒爺媽親鄰鄉鎮縣區島嶼灣澳臺" +
	"數碼賽攝聽監視錄帶盤機櫃檯櫥"

func hasTraditional(s string) bool {
	for _, r := range s {
		if strings.ContainsRune(traditionalChars, r) {
			return true
		}
	}
	return false
}
