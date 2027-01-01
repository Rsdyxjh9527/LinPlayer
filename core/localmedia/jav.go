package localmedia

import (
	"context"
	"path"
	"regexp"
	"sort"
	"strings"
	"time"
)

// 软件内番号刮削扫描分支：115 源里文件名带番号的文件不走 TMDB 聚类，
// 按番号本地抓元数据入库（ID jav:<番号>），同番号多文件合并 Versions
// （普通版 + 精品4K）。提不到番号的文件仍走原有 TMDB 路径，最终进
// Unmatched。本地能刮的先本地刮；评分/中文简介第三批服务器补缺。

// JavItemID 番号条目 ID。
func JavItemID(code string) string { return "jav:" + strings.ToUpper(strings.TrimSpace(code)) }

func isJavItemID(id string) bool { return strings.HasPrefix(id, "jav:") }

// 番号提取规则与 core/subtitles.ExtractJavCode 一致（localmedia 是 L1、
// subtitles 是 L2，不能反向依赖，故此处复制规则；改规则两边同步）。
var (
	reJavCodeFC2 = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])fc2(?:[-_ ]?ppv)?[-_ ]?(\d{5,})(?:[^\d]|$)`)
	reJavCode    = regexp.MustCompile(`(?i)(?:^|[^a-z0-9])([a-z]{2,10})[-_](\d{2,5})(?:[^\d]|$)|(?:^|[^a-z0-9])([a-z]{2,10})(\d{3,5})(?:[^\d]|$)`)
)

// extractJavCode 从文件名提取第一个番号并归一化（abp_984 / ABP984 → ABP-984），
// 没有返回空串。只看文件名不看路径，避免分类文件夹名误触发。
func extractJavCode(fileName string) string {
	name := fileName
	if m := reJavCodeFC2.FindStringSubmatch(name); m != nil {
		if strings.Contains(strings.ToUpper(m[0]), "PPV") {
			return "FC2-PPV-" + m[1]
		}
		return "FC2-" + m[1]
	}
	m := reJavCode.FindStringSubmatch(name)
	if m == nil {
		return ""
	}
	letters, digits := m[1], m[2]
	if letters == "" {
		letters, digits = m[3], m[4]
	}
	if letters == "" || digits == "" {
		return ""
	}
	return strings.ToUpper(letters) + "-" + digits
}

// javCategory 分类 = 扫描根下一级文件夹名（日产系下即演员文件夹/精品4K/其他）。
// 根目录直放的文件分类为空。
func javCategory(relPath string) string {
	relPath = strings.TrimPrefix(relPath, "/")
	if i := strings.Index(relPath, "/"); i > 0 {
		return relPath[:i]
	}
	return ""
}

// javIs4K 路径段含「精品4K」即 4K 版（与服务器库约定一致）。
func javIs4K(relPath string) bool {
	for _, seg := range strings.Split(relPath, "/") {
		if seg == "精品4K" {
			return true
		}
	}
	return false
}

// javProvider 懒初始化抓取器（测试可注入 m.Jav）。
func (m *ScanManager) javProvider() *JavProvider {
	m.javMu.Lock()
	defer m.javMu.Unlock()
	if m.Jav == nil {
		m.Jav = NewJavProvider()
	}
	return m.Jav
}

// processJavBatch 处理一批带番号文件：按番号分组抓元数据并绑定入库。
// 返回 (matched 文件数, 首个错误)。抓取失败不丢文件：建裸条目
// （标题【番号】+ 文件名）保证海报墙可见、可播，下次扫描重试补元数据
// （isUnchangedAndMatched 对无封面无标签的番号条目不跳过）。
func (m *ScanManager) processJavBatch(ctx context.Context, serverID string, files []discoveredVideo, onProgress func(name string)) (int, error) {
	byCode := map[string][]discoveredVideo{}
	var codes []string
	for _, dv := range files {
		code := extractJavCode(dv.Node.Name)
		if code == "" {
			continue
		}
		if _, ok := byCode[code]; !ok {
			codes = append(codes, code)
		}
		byCode[code] = append(byCode[code], dv)
	}
	sort.Strings(codes)

	matched := 0
	var firstErr error
	for _, code := range codes {
		if ctx.Err() != nil {
			return matched, ctx.Err()
		}
		dvs := byCode[code]
		if onProgress != nil {
			onProgress(code)
		}
		itemID := JavItemID(code)

		// 已有完整元数据且非全量重刮时不重复抓（增量）；裸条目重试抓。
		var existing *MovieItem
		m.Store.WithReadIndex(serverID, func(idx *MediaIndex) {
			if mov := idx.Movies[itemID]; mov != nil {
				cp := *mov
				existing = &cp
			}
		})
		var meta *JavMeta
		if existing == nil || !javMetaComplete(existing) {
			var err error
			meta, err = m.javProvider().Fetch(ctx, code)
			if err != nil && firstErr == nil {
				firstErr = err
			}
		}

		now := time.Now().Unix()
		m.Store.MutateIndex(serverID, func(idx *MediaIndex) {
			movie := idx.Movies[itemID]
			if movie == nil {
				movie = &MovieItem{ID: itemID, Code: code, AddedAt: now}
				idx.Movies[itemID] = movie
			}
			if meta != nil {
				applyJavMeta(movie, meta)
			}
			if movie.Title == "" {
				movie.Title = "【" + code + "】" + javBareTitle(dvs[0].Node.Name, code)
			}
			incoming := make([]FileBinding, 0, len(dvs))
			for _, dv := range dvs {
				fb := buildFileBinding(dv, ParsedFile{})
				if javIs4K(dv.Node.RelPath) {
					h := int64(2160)
					fb.ParsedHeight = &h
				}
				incoming = append(incoming, fb)
				delete(idx.Unmatched, fb.FileID)
				idx.FileMap[fb.FileID] = itemID
				if cat := javCategory(dv.Node.RelPath); cat != "" &&
					(movie.Category == "" || (movie.Category == "精品4K" && cat != "精品4K")) {
					movie.Category = cat
				}
			}
			movie.Versions = AggregateMultiVersions(movie.Versions, incoming)
			movie.UpdatedAt = now
		})
		// 服务器补评分/简介 + 内置翻译升级（失败静默降级）。
		m.enrichJavItem(ctx, serverID, itemID, code)
		matched += len(dvs)
	}
	return matched, firstErr
}

// javMetaComplete 条目元数据是否已刮全。封面空/AVIF 不算全（安卓
// 解码不稳真机空白）；标题/标签/片商含假名或繁体也不算全，下一轮
// 扫描重抓+翻译升级；缺评分/简介且服务器补缺已过重试期同样不算全
// （补到落本地后即算全，服务器没了不影响已补数据）。
func javMetaComplete(m *MovieItem) bool {
	if m == nil || m.PosterURL == "" || isAVIFURL(m.PosterURL) || hasKana(m.Title) {
		return false
	}
	if anyNeedsTranslate(m.Genres) {
		return false
	}
	if len(m.Studios) > 0 && needsTranslate(m.Studios[0].Name) &&
		normalizeStudio(m.Studios[0].Name) == m.Studios[0].Name {
		return false
	}
	if (m.Rating == 0 && !m.ManualRating) || m.Overview == "" {
		return time.Since(time.Unix(m.ServerMetaCheckedAt, 0)) <= serverMetaRetryTTL
	}
	return true
}

// applyJavMeta 把抓取结果写进条目。标题存「【番号】中文标题」保字幕
// 番号搜索/记忆链路；评分不在本地刮，绝不触碰 Rating（第三批服务器
// 补缺 + 用户可改，手动分不被覆盖）。
func applyJavMeta(movie *MovieItem, meta *JavMeta) {
	movie.Code = meta.Code
	if meta.Title != "" {
		movie.Title = "【" + meta.Code + "】" + meta.Title
	}
	if meta.OriginalTitle != "" {
		movie.OriginalTitle = meta.OriginalTitle
	}
	if len(meta.Genres) > 0 {
		movie.Genres = meta.Genres
		movie.Tags = meta.Genres
	}
	if meta.Studio != "" {
		movie.Studios = []StudioInfo{{Name: meta.Studio}}
	}
	if meta.PremiereDate != "" {
		movie.PremiereDate = meta.PremiereDate
		if len(meta.PremiereDate) >= 4 {
			var y int
			for _, c := range meta.PremiereDate[:4] {
				if c >= '0' && c <= '9' {
					y = y*10 + int(c-'0')
				}
			}
			if y > 0 {
				movie.Year = y
			}
		}
	}
	if meta.RuntimeSecs > 0 {
		movie.RuntimeSecs = meta.RuntimeSecs
	}
	if meta.PosterURL != "" {
		movie.PosterURL = meta.PosterURL
	}
	if len(meta.Actors) > 0 || meta.Director != "" {
		people := make([]PersonCredit, 0, len(meta.Actors)+1)
		// 导演标记 Type=Director 放首位，与 Emby 库口径一致；
		// 同演员推荐跳过导演的逻辑靠 type_ 区分。
		if meta.Director != "" {
			people = append(people, PersonCredit{Name: meta.Director, Type: "Director"})
		}
		for _, a := range meta.Actors {
			people = append(people, PersonCredit{Name: a, Type: "Actor"})
		}
		movie.People = people
	}
}

// javBareTitle 裸条目标题：文件名去扩展名、去番号与【番号】前缀。
func javBareTitle(fileName, code string) string {
	t := strings.TrimSuffix(fileName, path.Ext(fileName))
	t = strings.ReplaceAll(t, "【"+code+"】", "")
	t = strings.ReplaceAll(t, code, "")
	t = strings.Trim(t, " -_·")
	if t == "" {
		return code
	}
	return t
}
