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

// 保存设置不能把 config.json 的 bilibili 段洗掉。
//
// 控制台的投稿表单已随功能一起移除，前端整包 PUT 时这一段恒为零值；
// 而 handleConfig 是「整包替换 + 落盘」，不回填就等于用户点一次保存
// 把 cmd/bpublish 依赖的凭据（sessdata / bili_jct / dedeuserid）清干净，
// 界面上再也找不回来。
func TestHandleConfigPreservesBilibiliSection(t *testing.T) {
	t.Chdir(t.TempDir()) // CfgStore 用相对路径写 config.json，别让测试污染工作区
	prev := app.AppCfg()
	t.Cleanup(func() { app.CfgStore.Replace(prev) })

	app.CfgStore.Replace(config.Config{
		ScanInterval: 30,
		Workers:      1,
		Bilibili: config.BilibiliSettings{
			SessData:   "SESSDATA-VALUE",
			BiliJct:    "JCT-VALUE",
			DedeUserID: "UID-VALUE",
			Tid:        193,
		},
	})

	s := newTestServer()
	// 模拟现在的控制台：提交的整包里根本没有 bilibili 段
	body, err := json.Marshal(config.Config{ScanInterval: 60, Workers: 2})
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPut, "/api/v1/config", bytes.NewReader(body))
	req.Header.Set("Content-Type", "application/json")
	w := httptest.NewRecorder()
	s.handleConfig(w, req)

	if w.Result().StatusCode != http.StatusOK {
		t.Fatalf("状态码 = %d, body=%s", w.Result().StatusCode, w.Body.String())
	}
	got := app.AppCfg()
	if got.Bilibili.SessData != "SESSDATA-VALUE" || got.Bilibili.BiliJct != "JCT-VALUE" ||
		got.Bilibili.DedeUserID != "UID-VALUE" || got.Bilibili.Tid != 193 {
		t.Fatalf("bilibili 段被保存洗掉了: %+v", got.Bilibili)
	}
	// 回填不能顺手把用户真正改的字段也钉住
	if got.ScanInterval != 60 || got.Workers != 2 {
		t.Fatalf("其余配置应正常生效: ScanInterval=%d Workers=%d", got.ScanInterval, got.Workers)
	}
}
