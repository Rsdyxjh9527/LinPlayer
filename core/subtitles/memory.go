package subtitles

// 视频字幕记忆:用户给某个视频加载过的在线字幕,文件复制到持久目录,
// 下次播放同一视频(同服务器+同条目)直接挂载,不用再搜。
// 主/副字幕各记一份;用户手动移除时忘掉对应那份。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"

	"linplayer/core/paths"
)

type RememberRequest struct {
	Key         string `json:"key"` // 服务器|条目 id,前端拼
	LocalPath   string `json:"local_path"`
	Title       string `json:"title"`
	Lang        string `json:"lang"`
	Source      string `json:"source"`
	IsSecondary bool   `json:"is_secondary"`
}

type RecallRequest struct {
	Key string `json:"key"`
}

type RememberedSubtitle struct {
	Found       bool   `json:"found"`
	LocalPath   string `json:"local_path,omitempty"`
	Title       string `json:"title,omitempty"`
	Lang        string `json:"lang,omitempty"`
	Source      string `json:"source,omitempty"`
	Ext         string `json:"ext,omitempty"`
	IsSecondary bool   `json:"is_secondary"`
}

type RecallResponse struct {
	Primary   RememberedSubtitle `json:"primary"`
	Secondary RememberedSubtitle `json:"secondary"`
}

type memoryEntry struct {
	File      string `json:"file"`
	Title     string `json:"title"`
	Lang      string `json:"lang"`
	Source    string `json:"source"`
	Ext       string `json:"ext"`
	UpdatedAt int64  `json:"updated_at"`
}

func (s *Service) memoryDir() string {
	if s.memoryDirOverride != "" {
		return s.memoryDirOverride
	}
	return paths.SubtitleMemoryDir()
}

func memorySlotKey(key string, secondary bool) string {
	role := "primary"
	if secondary {
		role = "secondary"
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(key) + "|" + role))
	return hex.EncodeToString(sum[:16])
}

func (s *Service) loadMemoryIndex() map[string]memoryEntry {
	out := map[string]memoryEntry{}
	b, err := os.ReadFile(filepath.Join(s.memoryDir(), "index.json"))
	if err == nil {
		_ = json.Unmarshal(b, &out)
	}
	return out
}

func (s *Service) saveMemoryIndex(idx map[string]memoryEntry) error {
	if err := os.MkdirAll(s.memoryDir(), 0o755); err != nil {
		return err
	}
	b, err := json.Marshal(idx)
	if err != nil {
		return err
	}
	tmp := filepath.Join(s.memoryDir(), "index.json.tmp")
	if err := os.WriteFile(tmp, b, 0o644); err != nil {
		return err
	}
	return os.Rename(tmp, filepath.Join(s.memoryDir(), "index.json"))
}

func (s *Service) Remember(req RememberRequest) error {
	if strings.TrimSpace(req.Key) == "" || strings.TrimSpace(req.LocalPath) == "" {
		return errors.New("缺少记忆键或字幕路径")
	}
	src, err := os.Open(req.LocalPath)
	if err != nil {
		return err
	}
	defer src.Close()
	info, err := src.Stat()
	if err != nil || info.IsDir() || info.Size() == 0 || info.Size() > MaxSubtitleFileBytes {
		return errors.New("字幕文件不可记忆")
	}
	ext := DetectSubtitleExt(req.LocalPath, nil)
	if ext == "" {
		ext = "srt"
	}
	slot := memorySlotKey(req.Key, req.IsSecondary)
	fileName := slot + "." + ext
	if err := os.MkdirAll(s.memoryDir(), 0o755); err != nil {
		return err
	}
	dstPath := filepath.Join(s.memoryDir(), fileName)
	dst, err := os.Create(dstPath)
	if err != nil {
		return err
	}
	if _, err := io.Copy(dst, io.LimitReader(src, MaxSubtitleFileBytes)); err != nil {
		dst.Close()
		return err
	}
	if err := dst.Close(); err != nil {
		return err
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.loadMemoryIndex()
	if old, ok := idx[slot]; ok && old.File != fileName {
		_ = os.Remove(filepath.Join(s.memoryDir(), old.File))
	}
	idx[slot] = memoryEntry{
		File: fileName, Title: req.Title, Lang: req.Lang, Source: req.Source,
		Ext: ext, UpdatedAt: time.Now().Unix(),
	}
	return s.saveMemoryIndex(idx)
}

func (s *Service) recallSlot(idx map[string]memoryEntry, key string, secondary bool) RememberedSubtitle {
	e, ok := idx[memorySlotKey(key, secondary)]
	if !ok {
		return RememberedSubtitle{IsSecondary: secondary}
	}
	p := filepath.Join(s.memoryDir(), e.File)
	if st, err := os.Stat(p); err != nil || st.Size() == 0 {
		return RememberedSubtitle{IsSecondary: secondary}
	}
	return RememberedSubtitle{
		Found: true, LocalPath: p, Title: e.Title, Lang: e.Lang,
		Source: e.Source, Ext: e.Ext, IsSecondary: secondary,
	}
}

func (s *Service) Recall(key string) RecallResponse {
	s.mu.RLock()
	defer s.mu.RUnlock()
	idx := s.loadMemoryIndex()
	resp := RecallResponse{
		Primary:   s.recallSlot(idx, key, false),
		Secondary: s.recallSlot(idx, key, true),
	}
	// 旧记忆只按 服务器|条目id 记,服务器地址或条目 id 变了就对不上。
	// 按番号查时兜底扫描索引:字幕标题带同一番号的旧记忆也算命中。
	if !resp.Primary.Found && strings.HasPrefix(key, "code|") {
		code := strings.TrimPrefix(key, "code|")
		var best *memoryEntry
		for _, e := range idx {
			if ExtractJavCode(e.Title) != code {
				continue
			}
			if best == nil || e.UpdatedAt > best.UpdatedAt {
				ee := e
				best = &ee
			}
		}
		if best != nil {
			p := filepath.Join(s.memoryDir(), best.File)
			if st, err := os.Stat(p); err == nil && st.Size() > 0 {
				resp.Primary = RememberedSubtitle{
					Found: true, LocalPath: p, Title: best.Title, Lang: best.Lang,
					Source: best.Source, Ext: best.Ext,
				}
			}
		}
	}
	return resp
}

func (s *Service) ForgetMemory(key string, secondary bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	idx := s.loadMemoryIndex()
	slot := memorySlotKey(key, secondary)
	if e, ok := idx[slot]; ok {
		_ = os.Remove(filepath.Join(s.memoryDir(), e.File))
		delete(idx, slot)
		_ = s.saveMemoryIndex(idx)
	}
}
