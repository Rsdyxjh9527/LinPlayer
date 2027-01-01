package imgcache

import "testing"

func TestIsImage(t *testing.T) {
	if !IsImage([]byte{0xFF, 0xD8, 0xFF, 0xE0}) {
		t.Fatal("jpeg 应判为图片")
	}
	if IsImage([]byte("<html>not found</html>")) {
		t.Fatal("错误页不应判为图片")
	}
	if IsImage(nil) {
		t.Fatal("空不应判为图片")
	}
}

func TestDeleteMem(t *testing.T) {
	MemPut("bad-key", []byte("<html>x</html>"))
	if MemGet("bad-key") == nil {
		t.Fatal("应先命中内存层")
	}
	Delete("bad-key")
	if MemGet("bad-key") != nil {
		t.Fatal("Delete 后不应再命中")
	}
}
