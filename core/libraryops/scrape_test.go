package libraryops

import "testing"

func TestNormalizeScrapeCode(t *testing.T) {
	for _, c := range []struct {
		in   string
		want string // 空 = 不合法
	}{
		{"ABF-362", "ABF-362"},
		{" abf-362 ", "ABF-362"},
		{"SSIS-573", "SSIS-573"},
		{"FC2-PPV-1234567", "FC2-PPV-1234567"},
		{"fc2-ppv-12345", "FC2-PPV-12345"},
		{"AB-12", "AB-12"},
		{"", ""},
		{"没有番号", ""},
		{"ABF362", ""},
		{"ABF-362-LTX", ""},
		{"A-1", ""},
		{"FC2-PPV-123", ""},
	} {
		got, ok := normalizeScrapeCode(c.in)
		if c.want == "" {
			if ok {
				t.Errorf("normalizeScrapeCode(%q) = %q, want 不合法", c.in, got)
			}
			continue
		}
		if !ok || got != c.want {
			t.Errorf("normalizeScrapeCode(%q) = (%q, %v), want (%q, true)", c.in, got, ok, c.want)
		}
	}
}
