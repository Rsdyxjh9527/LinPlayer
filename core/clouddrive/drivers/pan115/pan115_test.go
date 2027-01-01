package pan115

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"linplayer/core/clouddrive/drv"
	"linplayer/core/source"
)

func testDriver(t *testing.T, handler http.HandlerFunc) (*Driver, *source.Server) {
	t.Helper()
	srv := httptest.NewServer(handler)
	t.Cleanup(srv.Close)
	d := New(nil)
	d.WebAPIBase = srv.URL
	d.ProAPIBase = srv.URL
	d.SetRateLimiter(drv.NewRateLimiter(drv.RateLimitConfig{}))
	tok := "UID=1_0; CID=c; SEID=s"
	return d, &source.Server{ID: "115://1", Token: &tok, Extra: map[string]string{"cookie": tok}}
}

func testNode() drv.FileNode {
	raw, _ := json.Marshal(map[string]string{"pick_code": "abc123pickcode"})
	return drv.FileNode{ID: "fid1", Name: "SSIS-573.mp4", Raw: raw}
}

func TestResolvePlayChromeDownurl(t *testing.T) {
	plain := []byte(`{"3593":{"file_name":"SSIS-573.mp4","file_size":9187992147,"pick_code":"abc123pickcode","url":{"url":"https://cdn.example/v.mp4?f=3"}}}`)
	m115DecodeFn = func(string, m115Key) ([]byte, error) { return plain, nil }
	defer func() { m115DecodeFn = m115Decode }()
	d, s := testDriver(t, func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/app/chrome/downurl" {
			t.Errorf("unexpected path %s", r.URL.Path)
			http.NotFound(w, r)
			return
		}
		if !strings.Contains(r.Header.Get("User-Agent"), "115Browser") {
			t.Errorf("chrome downurl must use 115Browser UA, got %q", r.Header.Get("User-Agent"))
		}
		_ = r.ParseForm()
		if r.Form.Get("data") == "" {
			t.Error("missing encrypted data param")
		}
		w.Header().Add("Set-Cookie", "acw_tc=fixture-ticket; Path=/; HttpOnly")
		fmt.Fprint(w, `{"state":true,"data":"encrypted-fixture"}`)
	})
	rp, err := d.ResolvePlay(context.Background(), nil, s, testNode(), "")
	if err != nil {
		t.Fatal(err)
	}
	if rp.URL != "https://cdn.example/v.mp4?f=3" {
		t.Fatalf("url = %q", rp.URL)
	}
	if rp.UserAgentOverride == nil || !strings.Contains(*rp.UserAgentOverride, "115Browser") {
		t.Fatalf("UA override not propagated: %+v", rp.UserAgentOverride)
	}
	if !strings.Contains(rp.HTTPHeaders["Cookie"], "UID=1_0") ||
		!strings.Contains(rp.HTTPHeaders["Cookie"], "acw_tc=fixture-ticket") {
		t.Fatalf("cookie must merge login + downurl Set-Cookie (acw_tc), got %q", rp.HTTPHeaders["Cookie"])
	}
}

func TestResolvePlayFallsBackToWeb(t *testing.T) {
	d, s := testDriver(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/chrome/downurl":
			fmt.Fprint(w, `{"state":false,"msg":"提取码不能为空"}`)
		case "/files/download":
			fmt.Fprint(w, `{"state":true,"file_url":"https://cdn.example/small.mp4"}`)
		default:
			http.NotFound(w, r)
		}
	})
	rp, err := d.ResolvePlay(context.Background(), nil, s, testNode(), "")
	if err != nil {
		t.Fatal(err)
	}
	if rp.URL != "https://cdn.example/small.mp4" {
		t.Fatalf("url = %q", rp.URL)
	}
}

func TestResolvePlayBothFail(t *testing.T) {
	d, s := testDriver(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/app/chrome/downurl":
			fmt.Fprint(w, `{"state":false,"msg":"chrome 通道失败"}`)
		case "/files/download":
			fmt.Fprint(w, `{"state":false,"msg":"文件大小超出限制，请使用115电脑端下载"}`)
		default:
			http.NotFound(w, r)
		}
	})
	_, err := d.ResolvePlay(context.Background(), nil, s, testNode(), "")
	if err == nil || !strings.Contains(err.Error(), "chrome 通道失败") || !strings.Contains(err.Error(), "文件大小超出限制") {
		t.Fatalf("err = %v", err)
	}
}

func TestM115EncodeShape(t *testing.T) {
	key := m115GenerateKey()
	out := m115Encode([]byte(`{"pickcode":"abc"}`), key)
	raw, err := base64.StdEncoding.DecodeString(out)
	if err != nil {
		t.Fatal(err)
	}
	if len(raw)%m115KeyLength != 0 {
		t.Fatalf("cipher len %d not multiple of key length %d", len(raw), m115KeyLength)
	}
}
