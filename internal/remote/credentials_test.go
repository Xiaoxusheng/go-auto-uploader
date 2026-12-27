package remote

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
)

func TestSameServiceNormalization(t *testing.T) {
	cases := []struct {
		a, b string
		want bool
	}{
		{"http://127.0.0.1:5244", "http://127.0.0.1:5244/", true},
		{"HTTP://Example.COM:80/alist/", "http://example.com/alist", true},
		{"https://media.example.com:443", "HTTPS://MEDIA.EXAMPLE.COM/", true},
		{"http://127.0.0.1:5244", "http://127.0.0.1:5245", false},
		{"http://127.0.0.1:5244/a", "http://127.0.0.1:5244/b", false},
		{"http://127.0.0.1:5244", "https://127.0.0.1:5244", false},
	}
	for _, tc := range cases {
		if got := SameService(tc.a, tc.b); got != tc.want {
			t.Errorf("SameService(%q, %q) = %v, want %v", tc.a, tc.b, got, tc.want)
		}
	}
}

func TestValidateCredentialChangeAndResolveCheck(t *testing.T) {
	const (
		oldSrv  = "http://127.0.0.1:5244"
		oldUser = "admin"
		oldPass = "old-secret-pass"
	)

	// 同服务同账号允许自动回填原密码。
	srv, user, pass, err := ResolveCheckCredentials(oldSrv, oldUser, oldPass, "HTTP://127.0.0.1:5244/", "", "", false)
	if err != nil || srv != "HTTP://127.0.0.1:5244/" || user != oldUser || pass != oldPass {
		t.Fatalf("same service should reuse credentials: srv=%q user=%q pass=%q err=%v", srv, user, pass, err)
	}

	// 更换目标服务：非管理员拒绝。
	if _, _, _, err := ResolveCheckCredentials(oldSrv, oldUser, oldPass, "http://127.0.0.1:9999", "newu", "newp", false); err == nil {
		t.Fatal("non-admin changing server must fail")
	}

	// 更换目标服务：缺少完整新凭据拒绝。
	if _, _, _, err := ResolveCheckCredentials(oldSrv, oldUser, oldPass, "http://127.0.0.1:9999", "", "", true); err == nil {
		t.Fatal("changing server without new credentials must fail")
	}

	// 更换目标服务：复用旧密码拒绝。
	if _, _, _, err := ResolveCheckCredentials(oldSrv, oldUser, oldPass, "http://127.0.0.1:9999", "newu", oldPass, true); err == nil {
		t.Fatal("changing server while reusing old password must fail")
	}

	// 更换账号但复用旧密码同样拒绝。
	if err := ValidateCredentialChange(oldSrv, oldUser, oldPass, oldSrv, "other-user", oldPass); err == nil {
		t.Fatal("changing user while reusing old password must fail")
	}

	// 非法 URL（含 userinfo/query/fragment/非 HTTP 协议）拒绝。
	for _, bad := range []string{
		"ftp://127.0.0.1:5244",
		"http://u:p@127.0.0.1:5244",
		"http://127.0.0.1:5244?x=1",
		"http://127.0.0.1:5244#frag",
	} {
		if _, _, _, err := ResolveCheckCredentials(oldSrv, oldUser, oldPass, bad, "newu", "newp", true); err == nil {
			t.Errorf("invalid url %q should fail", bad)
		}
	}

	// 管理员 + 完整独立新凭据放行。
	srv, user, pass, err = ResolveCheckCredentials(oldSrv, oldUser, oldPass, "http://127.0.0.1:9999", "newu", "brand-new-pass", true)
	if err != nil || srv != "http://127.0.0.1:9999" || user != "newu" || pass != "brand-new-pass" {
		t.Fatalf("admin with distinct credentials should pass: srv=%q user=%q err=%v", srv, user, err)
	}
}

func TestOpenListClientBlocksCrossHostRedirectWithCredentials(t *testing.T) {
	var evilHits atomic.Int32
	evilSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		evilHits.Add(1)
		w.WriteHeader(http.StatusOK)
	}))
	defer evilSrv.Close()

	origSrv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		http.Redirect(w, r, evilSrv.URL+"/api/auth/login", http.StatusTemporaryRedirect)
	}))
	defer origSrv.Close()

	cli := NewOpenListClient(origSrv.URL, "secret-user", "secret-pass", &http.Client{})
	if err := cli.Login(context.Background()); err == nil {
		t.Fatal("expected Login to fail when redirected cross-host")
	}
	if hits := evilHits.Load(); hits != 0 {
		t.Fatalf("cross-host redirect target received %d request(s), want 0", hits)
	}
}
