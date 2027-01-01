package translate

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
)

func TestFreeTranslateMicrosoftBatch(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		var in []string
		_ = json.NewDecoder(r.Body).Decode(&in)
		out := make([]map[string]any, len(in))
		for i, s := range in {
			out[i] = map[string]any{"translations": []map[string]string{{"text": "译:" + s, "to": "zh-Hans"}}}
		}
		_ = json.NewEncoder(w).Encode(out)
	}))
	defer srv.Close()

	tr := &FreeTranslator{MSEndpoint: srv.URL, GoogleEndpoint: srv.URL, CacheDir: t.TempDir()}
	got, err := tr.TranslateTexts(context.Background(), []string{"大切な彼女", "大切な彼女", ""})
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != "译:大切な彼女" || got[1] != got[0] || got[2] != "" {
		t.Fatalf("got %q", got)
	}
	// 第二次走缓存，不再打接口。
	if _, err := tr.TranslateTexts(context.Background(), []string{"大切な彼女"}); err != nil {
		t.Fatal(err)
	}
	if calls.Load() != 1 {
		t.Fatalf("calls=%d want 1 (cache)", calls.Load())
	}
}

func TestFreeTranslateFallsBackToGoogle(t *testing.T) {
	ms := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusTooManyRequests)
	}))
	defer ms.Close()
	goog := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.URL.RawQuery, "client=gtx") {
			t.Errorf("query %s", r.URL.RawQuery)
		}
		_, _ = w.Write([]byte(`[[["我亲爱的女朋友","大切な彼女",null,null,3]],null,"ja"]`))
	}))
	defer goog.Close()

	tr := &FreeTranslator{MSEndpoint: ms.URL, GoogleEndpoint: goog.URL, CacheDir: "-"}
	got, err := tr.TranslateTexts(context.Background(), []string{"大切な彼女"})
	if err != nil {
		t.Fatal(err)
	}
	if got[0] != "我亲爱的女朋友" {
		t.Fatalf("got %q", got)
	}
}

func TestFreeTranslateAllFailKeepsOriginal(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusServiceUnavailable)
	}))
	defer srv.Close()
	tr := &FreeTranslator{MSEndpoint: srv.URL, GoogleEndpoint: srv.URL, CacheDir: "-"}
	got, err := tr.TranslateTexts(context.Background(), []string{"大切な彼女"})
	if err == nil {
		t.Fatal("want error")
	}
	if got[0] != "大切な彼女" {
		t.Fatalf("original lost: %q", got)
	}
}
