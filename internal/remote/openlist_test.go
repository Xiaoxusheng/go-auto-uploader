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
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		_, _ = w.Write([]byte(`{"code":401}`))
	}))
	defer srv.Close()
	c := NewOpenListClient(srv.URL, "u", "p", srv.Client())
	if err := c.Login(context.Background()); err == nil {
		t.Fatal("expected login error")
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
