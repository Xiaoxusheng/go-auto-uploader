package remote

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
)

func TestOpenListLoginAndPut(t *testing.T) {
	t.Parallel()
	var putAuth, putPath string
	var putLen int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/auth/login":
			_ = r.ParseForm()
			if r.Form.Get("Username") != "admin" || r.Form.Get("Password") != "secret" {
				w.WriteHeader(http.StatusUnauthorized)
				return
			}
			_, _ = w.Write([]byte(`{"code":200,"data":{"token":"tok-123"}}`))
		case r.URL.Path == "/api/fs/put":
			putAuth = r.Header.Get("Authorization")
			putPath = r.Header.Get("File-Path")
			putLen = r.ContentLength
			_, _ = io.Copy(io.Discard, r.Body)
			_, _ = w.Write([]byte(`{"code":200,"message":"ok"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewOpenListClient(srv.URL, "admin", "secret", srv.Client())
	ctx := context.Background()
	if err := c.Login(ctx); err != nil {
		t.Fatal(err)
	}
	if c.Token() != "tok-123" {
		t.Fatalf("token=%q", c.Token())
	}

	body := strings.NewReader("hello")
	res, err := c.Put(ctx, "/dest/a.ts", body, 5)
	if err != nil {
		t.Fatal(err)
	}
	if !res.OK() {
		t.Fatalf("put result %+v", res)
	}
	if putAuth != "tok-123" || putPath != "/dest/a.ts" || putLen != 5 {
		t.Fatalf("put meta auth=%q path=%q len=%d", putAuth, putPath, putLen)
	}
}

func TestOpenListLoginFail(t *testing.T) {
	t.Parallel()
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{"business 401", http.StatusOK, `{"code":401}`},
		{"http 500 with code 200", http.StatusInternalServerError, `{"code":200,"data":{"token":"tok"}}`},
		{"html login page", http.StatusOK, `<html>login</html>`},
		{"empty token", http.StatusOK, `{"code":200,"data":{"token":""}}`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = w.Write([]byte(tc.body))
			}))
			defer srv.Close()
			c := NewOpenListClient(srv.URL, "u", "p", srv.Client())
			if err := c.Login(context.Background()); err == nil {
				t.Fatalf("%s: expected login error", tc.name)
			}
			if c.Token() != "" {
				t.Fatalf("%s: token should remain empty, got %q", tc.name, c.Token())
			}
		})
	}
}

func TestPutRequiresExplicitSuccess(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		want   bool
	}{
		{"ok", 200, `{"code":200}`, true},
		{"html", 200, "<html>login</html>", false},
		{"no code", 200, `{"message":"failed"}`, false},
		{"zero", 200, `{"code":0}`, false},
		{"empty", 200, "", false},
		{"trailing", 200, `{"code":200}error`, false},
		{"business failure", 200, `{"code":500}`, false},
		{"http failure", 500, `{"code":200}`, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				io.Copy(io.Discard, r.Body)
				w.WriteHeader(tc.status)
				io.WriteString(w, tc.body)
			}))
			defer srv.Close()
			c := NewOpenListClient(srv.URL, "", "", srv.Client())
			res, err := c.Put(context.Background(), "/test", strings.NewReader("x"), 1)
			if ok := err == nil && res != nil && res.OK(); ok != tc.want {
				t.Fatalf("res=%+v err=%v", res, err)
			}
		})
	}
}

func TestBoundClientKeepsDestination(t *testing.T) {
	c := NewOpenListClient("https://first.invalid/", "first", "", nil)
	c.token = "test-token"
	bound, server, account := c.Bound()
	c.SetCredentials("https://second.invalid", "second", "")
	if c.Token() != "" || bound.Token() == "" || server != "https://first.invalid" || account != "first" {
		t.Fatal("更换目标时沿用了错误的令牌或账号")
	}
}

func TestCheckPathUnambiguousMetadata(t *testing.T) {
	for _, body := range []string{
		`{"code":200,"data":{"size":123,"hash_info":{"SHA-256":"abc"}}}`,
		`{"code":200,"data":{"size":123,"hashinfo":"{\"sha256\":\"abc\"}"}}`,
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { io.WriteString(w, body) }))
		c := NewOpenListClient(srv.URL, "", "", srv.Client())
		res, err := c.CheckPath(context.Background(), "/test")
		srv.Close()
		if err != nil || !res.Exists || res.IsDir || res.Size != 123 || res.SHA256 != "abc" {
			t.Fatalf("res=%+v err=%v", res, err)
		}
	}
}

func TestOpenListVerifyBasePath(t *testing.T) {
	t.Parallel()
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/login":
			_, _ = w.Write([]byte(`{"code":200,"data":{"token":"tok-ok"}}`))
		case "/api/fs/get":
			if r.Header.Get("Authorization") != "tok-ok" {
				_, _ = w.Write([]byte(`{"code":401,"message":"unauthorized"}`))
				return
			}
			var req struct {
				Path string `json:"path"`
			}
			_ = json.NewDecoder(r.Body).Decode(&req)
			switch req.Path {
			case "/百度网盘":
				_, _ = w.Write([]byte(`{"code":200,"message":"success","data":{"name":"百度网盘","is_dir":true}}`))
			case "/百度网盘/直播归档":
				_, _ = w.Write([]byte(`{"code":500,"message":"object not found"}`))
			default:
				_, _ = w.Write([]byte(`{"code":500,"message":"failed get storage: storage not found"}`))
			}
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer srv.Close()

	c := NewOpenListClient(srv.URL, "admin", "pass", srv.Client())
	if err := c.Login(context.Background()); err != nil {
		t.Fatal(err)
	}

	// 1. 挂载根存在
	exists, mountOK, detail, err := c.VerifyBasePath(context.Background(), "/百度网盘")
	if err != nil || !exists || !mountOK {
		t.Fatalf("/百度网盘 应通过: exists=%v mountOK=%v detail=%q err=%v", exists, mountOK, detail, err)
	}
	// 2. 挂载根存在、子目录待首次上传自动创建
	exists, mountOK, detail, err = c.VerifyBasePath(context.Background(), "/百度网盘/直播归档")
	if err != nil || exists || !mountOK {
		t.Fatalf("/百度网盘/直播归档 应判挂载点可用: exists=%v mountOK=%v detail=%q err=%v", exists, mountOK, detail, err)
	}
	// 3. 未挂载的 /home 明确报 storage not found
	exists, mountOK, detail, err = c.VerifyBasePath(context.Background(), "/home")
	if err != nil || exists || mountOK || !IsStorageNotFoundMessage(detail) {
		t.Fatalf("/home 应判存储未找到: exists=%v mountOK=%v detail=%q err=%v", exists, mountOK, detail, err)
	}
}
