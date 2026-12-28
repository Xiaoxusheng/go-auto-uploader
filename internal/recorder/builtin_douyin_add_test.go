package recorder

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"
)

func TestRecorderAddDouyinWebRID(t *testing.T) {
	const (
		first  = "900000000001"
		second = "900000000002"
		base   = "https://live.douyin.com/"
		share  = "https://www.douyin.com/?live_web_rid=" + first + "&recommend=1附带分享文字"
		other  = "https://www.douyin.com/?live_web_rid=" + second + "&recommend=1"
	)
	// 临时配置、名单和请求解析钩子。预置停机标记，让新协程在首次探测前退出。
	setup := func(t *testing.T, original string) {
		t.Helper()
		setupRecorderSettings(t, "config.json")
		if err := os.WriteFile("builtin_urls.txt", []byte(original), 0600); err != nil {
			t.Fatal(err)
		}
		previous := builtinShuttingDown.Swap(true)
		t.Cleanup(func() {
			if !WaitActiveTasks(3 * time.Second) {
				t.Fatal("测试监控未按停机标记退出")
			}
			builtinShuttingDown.Store(previous)
			for _, id := range []string{first, second} {
				key := "Douyin_" + id
				builtinTaskStates.Delete(key)
				builtinStatusMap.Delete(key)
				builtinCustomNames.Delete(key)
				builtinTaskFlags.Delete(builtinFlagsKey("Douyin", id))
				douyinWebRidCache.Delete(base + id)
			}
		})
	}
	post := func(t *testing.T, input string, want int) {
		t.Helper()
		body, err := json.Marshal(map[string]string{"platform": "Douyin", "url": input})
		if err != nil {
			t.Fatal(err)
		}
		r := httptest.NewRequest(http.MethodPost, "/api/v1/builtin_recorder/add", bytes.NewReader(body))
		w := httptest.NewRecorder()
		apiRecorderAdd(w, r)
		if w.Code != want || strings.TrimSpace(w.Body.String()) == "" {
			t.Fatalf("添加接口返回 %d %q，期望 %d 且有响应内容", w.Code, w.Body.String(), want)
		}
	}

	t.Run("单条链接保留备注", func(t *testing.T) {
		setup(t, "")
		post(t, share+",主播:测试主播", http.StatusOK)
		if got := readTempTxt(t); got != base+first+",主播:测试主播\n" {
			t.Fatalf("未正确落盘: %q", got)
		}
		if name, _ := builtinCustomNames.Load("Douyin_" + first); name != "测试主播" {
			t.Fatalf("房间号或昵称未正确保存: %v", name)
		}
	})
	t.Run("批量每行独立解析", func(t *testing.T) {
		setup(t, "")
		post(t, share+"\r\n"+other, http.StatusOK)
		if got := readTempTxt(t); got != base+first+"\n"+base+second+"\n" {
			t.Fatalf("批量写入结果错误: %q", got)
		}
	})
	t.Run("标准地址和推荐页指向同一已监控房间", func(t *testing.T) {
		const original = base + first + ",主播:原名,录屏:1\n"
		setup(t, original)
		builtinActiveTasks.Store("Douyin_"+first, true)
		t.Cleanup(func() { builtinActiveTasks.Delete("Douyin_" + first) })
		post(t, share, http.StatusBadRequest)
		post(t, base+first, http.StatusBadRequest)
		if got := readTempTxt(t); got != original {
			t.Fatalf("重复请求改写了名单: %q", got)
		}
	})
	for _, test := range []struct{ name, input string }{
		{"无房间号", "https://www.douyin.com/?recommend=1"},
		{"空房间号", "https://www.douyin.com/?live_web_rid=&recommend=1"},
		{"非数字房间号", "https://www.douyin.com/?live_web_rid=12oops34"},
		{"一行包含两个不同房间", "[" + share + "](" + other + ")"},
	} {
		t.Run(test.name, func(t *testing.T) {
			setup(t, "")
			post(t, test.input, http.StatusBadRequest)
			if got := readTempTxt(t); got != "" {
				t.Fatalf("无效输入写入了名单: %q", got)
			}
		})
	}
}
