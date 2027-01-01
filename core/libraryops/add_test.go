package libraryops

import "testing"

func TestClassifyLink(t *testing.T) {
	cases := []struct {
		link string
		kind string // 空 = 不合法
		norm string // 规范化结果(空 = 与输入相同)
	}{
		{"magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567", "magnet", ""},
		{"magnet:?xt=urn:btih:0123456789ABCDEF0123456789ABCDEF01234567&dn=ABC-123", "magnet", ""},
		{"magnet:?dn=ABC-123&xt=urn:btih:abcdefghijklmnopqrstuvwxyz234567", "magnet", ""},
		{"  magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567  ", "magnet",
			"magnet:?xt=urn:btih:0123456789abcdef0123456789abcdef01234567"},
		{"https://115.com/s/swabc123?password=ab12", "share", ""},
		{"https://115cdn.com/s/swabc123", "share", ""},
		{"https://anxia.com/s/swabc123?password=ab12#", "share", ""},
		{"https://share.115.com/swabc123", "share", ""},
		{"115.com/s/swabc123?password=ab12", "share", "https://115.com/s/swabc123?password=ab12"},
		{"magnet:?xt=urn:btih:tooshort", "", ""},
		{"magnet:?dn=ABC-123", "", ""},
		{"https://115.com/files?cid=0", "", ""},
		{"https://example.com/s/swabc123", "", ""},
		{"ed2k://|file|avfan07.com@STARS-734.restored_prob4.mp4|25565608270|34F218258FE68059462FD2CFD3F38A2A|/", "ed2k", ""},
		{"ed2k://|file|a.mkv|123|0123456789abcdef|/", "", ""},
		{"ed2k://|file|a.mkv|不是数字|0123456789abcdef0123456789abcdef|/", "", ""},
		{"", "", ""},
		{"随便一段文字", "", ""},
	}
	for _, c := range cases {
		kind, norm, ok := classifyLink(c.link)
		if c.kind == "" {
			if ok {
				t.Errorf("classifyLink(%q) = %q, want 不合法", c.link, kind)
			}
			continue
		}
		wantNorm := c.norm
		if wantNorm == "" {
			wantNorm = c.link
		}
		if !ok || kind != c.kind || norm != wantNorm {
			t.Errorf("classifyLink(%q) = (%q, %q, %v), want (%q, %q, true)",
				c.link, kind, norm, ok, c.kind, wantNorm)
		}
	}
}

func TestValidSavePath(t *testing.T) {
	for _, ok := range []string{"", "/日产系", "/日产系/精品4K", "/日产系/濑户环奈"} {
		if !validSavePath(ok) { t.Errorf("validSavePath(%q)=false, want true", ok) }
	}
	for _, bad := range []string{"/国产系", "/日产系/../国产系", "日产系/精品4K", "/日产系//精品4K", "/etc"} {
		if validSavePath(bad) { t.Errorf("validSavePath(%q)=true, want false", bad) }
	}
}
