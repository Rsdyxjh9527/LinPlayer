package prefetch

import (
	"os"
	"path/filepath"
	"testing"
	"time"
)

func writePart(t *testing.T, dir, name string, size int64, mod time.Time) string {
	t.Helper()
	p := filepath.Join(dir, name)
	if err := os.WriteFile(p, make([]byte, size), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.Chtimes(p, mod, mod); err != nil {
		t.Fatal(err)
	}
	return p
}

func exists(p string) bool {
	_, err := os.Stat(p)
	return err == nil
}

// 超限按最旧删、正在播放的不删、未超不删、不限不删。
func TestTrimToLimit(t *testing.T) {
	dir := t.TempDir()
	now := time.Now()
	old := writePart(t, dir, "s1_1_0.part", 100, now.Add(-3*time.Hour))
	mid := writePart(t, dir, "s1_2_1.part", 100, now.Add(-2*time.Hour))
	playing := writePart(t, dir, "s1_3_2.part", 100, now.Add(-4*time.Hour)) // 最旧但在播
	markActive(playing, true)
	defer markActive(playing, false)

	// 总量 300,上限 250:只删最旧的非活跃文件
	trimDir(dir, 250)
	if exists(old) {
		t.Fatal("超限应删最旧的非活跃缓存")
	}
	if !exists(mid) || !exists(playing) {
		t.Fatal("删到上限以下就该停,且正在播放的不能删")
	}

	// 未超限不删
	trimDir(dir, 250)
	if !exists(mid) {
		t.Fatal("未超限不应删除")
	}

	// 不限(0)不删:TrimToLimit 直接返回
	TrimToLimit(0)
	if !exists(mid) {
		t.Fatal("不限时不应删除")
	}
}
