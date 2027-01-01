package libraryops

import (
	"context"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestFetchServerMeta(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/meta" || r.URL.Query().Get("code") != "SSIS-573" {
			t.Errorf("path %s", r.URL)
		}
		if r.Header.Get("Authorization") != "Bearer test-token" {
			t.Errorf("auth header missing")
		}
		_, _ = w.Write([]byte(`{"ok":true,"meta":{"code":"SSIS-573","title":"SSIS-573 中文标题","overview":"简介","rating":4.58,"genres":["痴女"],"actors":["miru"],"studio":"S1"}}`))
	}))
	defer srv.Close()
	meta, err := fetchServerMeta(context.Background(), srv.URL, "test-token", "ssis-573")
	if err != nil {
		t.Fatal(err)
	}
	if meta.Rating != 4.58 || meta.Overview != "简介" || meta.Actors[0] != "miru" {
		t.Fatalf("meta %+v", meta)
	}
}

func TestFetchServerMetaNotFound(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusNotFound)
		_, _ = w.Write([]byte(`{"ok":false,"error":"not in library"}`))
	}))
	defer srv.Close()
	meta, err := fetchServerMeta(context.Background(), srv.URL, "test-token", "XXXX-000")
	if err != nil || meta != nil {
		t.Fatalf("meta=%v err=%v want nil,nil", meta, err)
	}
}
