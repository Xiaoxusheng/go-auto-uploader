package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"upload/internal/app"
	"upload/internal/config"
)

func TestHandleConfigRemoteBasePathAndCheckAPI(t *testing.T) {
	t.Chdir(t.TempDir())
	prev := app.AppCfg()
	t.Cleanup(func() { app.CfgStore.Replace(prev) })

	mockOpenList := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/auth/login":
			_, _ = w.Write([]byte(`{"code":200,"data":{"token":"tok-1"}}`))
		case "/api/fs/get":
			var body struct {
				Path string `json:"path"`
			}
			_ = json.NewDecoder(r.Body).Decode(&body)
			if body.Path == "/百度网盘" {
				_, _ = w.Write([]byte(`{"code":200,"message":"success"}`))
				return
			}
			_, _ = w.Write([]byte(`{"code":500,"message":"failed get storage: storage not found"}`))
		default:
			w.WriteHeader(http.StatusNotFound)
		}
	}))
	defer mockOpenList.Close()

	s := newTestServer()

	// 1. PUT /api/v1/config 保存并归一化自定义 remoteBasePath
	putBody, _ := json.Marshal(config.Config{
		ScanInterval:   30,
		Workers:        2,
		RemoteServer:   mockOpenList.URL,
		RemoteUser:     "admin",
		RemotePass:     "secret",
		RemoteBasePath: "百度网盘/",
	})
	reqPut := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(putBody))
	reqPut.Header.Set("Content-Type", "application/json")
	wPut := httptest.NewRecorder()
	s.handleConfig(wPut, reqPut)
	if wPut.Result().StatusCode != http.StatusOK {
		t.Fatalf("PUT config status=%d body=%s", wPut.Result().StatusCode, wPut.Body.String())
	}
	if got := app.AppCfg().RemoteBaseDir(); got != "/百度网盘" {
		t.Fatalf("RemoteBaseDir = %q, want /百度网盘", got)
	}
	if got := app.EffectiveSafeBaseDir(); got != "/百度网盘/_safe_uploads" {
		t.Fatalf("EffectiveSafeBaseDir = %q, want /百度网盘/_safe_uploads", got)
	}

	// 2. POST /api/v1/config/check-remote-path 检测有效挂载点
	chkOKBody, _ := json.Marshal(map[string]string{
		"remoteServer":   mockOpenList.URL,
		"remoteUser":     "admin",
		"remotePass":     "secret",
		"remoteBasePath": "/百度网盘",
	})
	reqOK := httptest.NewRequest(http.MethodPost, "/api/v1/config/check-remote-path", bytes.NewReader(chkOKBody))
	wOK := httptest.NewRecorder()
	s.handleCheckRemotePath(wOK, reqOK)
	var respOK struct {
		Code int `json:"code"`
		Data struct {
			OK               bool   `json:"ok"`
			ResolvedBase     string `json:"resolved_base"`
			ResolvedSafeBase string `json:"resolved_safe_base"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wOK.Body.Bytes(), &respOK); err != nil {
		t.Fatalf("parse respOK: %v body=%s", err, wOK.Body.String())
	}
	if !respOK.Data.OK || respOK.Data.ResolvedBase != "/百度网盘" || respOK.Data.ResolvedSafeBase != "/百度网盘/_safe_uploads" {
		t.Fatalf("有效挂载点检测不符: %+v", respOK)
	}

	// 3. POST /api/v1/config/check-remote-path 检测未挂载的 /home
	chkBadBody, _ := json.Marshal(map[string]string{
		"remoteServer":   mockOpenList.URL,
		"remoteUser":     "admin",
		"remotePass":     "secret",
		"remoteBasePath": "/home",
	})
	reqBad := httptest.NewRequest(http.MethodPost, "/api/v1/config/check-remote-path", bytes.NewReader(chkBadBody))
	wBad := httptest.NewRecorder()
	s.handleCheckRemotePath(wBad, reqBad)
	var respBad struct {
		Data struct {
			OK      bool   `json:"ok"`
			MountOK bool   `json:"mount_ok"`
			Message string `json:"message"`
		} `json:"data"`
	}
	if err := json.Unmarshal(wBad.Body.Bytes(), &respBad); err != nil {
		t.Fatalf("parse respBad: %v body=%s", err, wBad.Body.String())
	}
	if respBad.Data.OK || respBad.Data.MountOK {
		t.Fatalf("未挂载 /home 应返回 ok=false: %+v", respBad)
	}
}
