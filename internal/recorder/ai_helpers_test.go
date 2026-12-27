package recorder

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
)

func clearReviewRoom(t *testing.T, roomID string) {
	t.Helper()
	key := "Bilibili_" + roomID
	t.Cleanup(func() {
		builtinStatusMap.Delete(key)
		builtinTaskStates.Delete(key)
		builtinCustomNames.Delete(key)
		builtinTaskFlags.Delete(builtinFlagsKey("Bilibili", roomID))
		builtinCancels.Delete(key)
		clearConfigRestart(key)
	})
}

func TestAIAddDuplicatePreservesDiskAndMemory(t *testing.T) {
	setupRecorderSettings(t, "config.json")
	const original = "#https://live.bilibili.com/780001,主播:原名,高光:1\nhttps://live.bilibili.com/780002\n"
	if err := os.WriteFile("builtin_urls.txt", []byte(original), 0600); err != nil {
		t.Fatal(err)
	}
	clearReviewRoom(t, "780001")
	clearReviewRoom(t, "780002")
	// 模拟刚启动，暂停行没有监控协程，另一行尚未从磁盘热加载。
	builtinTaskStates.Store("Bilibili_780001", "paused")
	builtinCustomNames.Store("Bilibili_780001", "原名")
	setBuiltinTaskFlags("Bilibili", "780001", BuiltinTaskFlags{Highlight: 1})
	got := AddLines("", []string{"#https://live.bilibili.com/780001,主播:新名", "#https://live.bilibili.com/780002"})
	if got.Duplicates != 2 || got.Added != 0 || readTempTxt(t) != original {
		t.Fatalf("重复导入改动了名单: %+v, %q", got, readTempTxt(t))
	}
	if name, _ := builtinCustomNames.Load("Bilibili_780001"); name != "原名" || getBuiltinTaskFlags("Bilibili", "780001").Highlight != 1 {
		t.Fatal("重复添加改动了备注或策略")
	}
	got = AddLines("", []string{"https://live.bilibili.com/780001"})
	if got.Duplicates != 1 || readTempTxt(t) != original {
		t.Fatal("重复添加不能代替 resume")
	}
}

func TestAIAddRepeatedPausedLineOnce(t *testing.T) {
	setupRecorderSettings(t, "config.json")
	clearReviewRoom(t, "780003")
	const line = "#https://live.bilibili.com/780003"
	got := AddLines("", []string{line, line})
	if got.Added != 1 || got.Duplicates != 1 || readTempTxt(t) != line+"\n" {
		t.Fatalf("重复添加结果异常: %+v", got)
	}
	if state, _ := builtinTaskStates.Load("Bilibili_780003"); state != "paused" {
		t.Fatalf("暂停态丢失: %v", state)
	}
}

func TestSingleRecorderWriteFailureDoesNotPublish(t *testing.T) {
	setupRecorderSettings(t, "config.json")
	if err := os.Mkdir("builtin_urls.txt", 0700); err != nil {
		t.Fatal(err)
	}
	const id = "780004"
	const key = "Bilibili_" + id
	clearReviewRoom(t, id)
	clearReviewRoom(t, "780005")
	if got := AddLines("", []string{"#https://live.bilibili.com/780005"}); got.Errors != 1 || got.Added != 0 {
		t.Errorf("名单写入失败误报新增: %+v", got)
	}
	if _, ok := builtinStatusMap.Load("Bilibili_780005"); ok {
		t.Fatal("新增失败却写入了内存")
	}
	quality := "hd"
	for _, action := range []string{"pause", "delete", "set_flags", "resume"} {
		start := "running"
		if action == "resume" {
			start = "paused"
		}
		ctx, cancel := context.WithCancel(context.Background())
		builtinCancels.Store(key, cancel)
		builtinTaskStates.Store(key, start)
		builtinStatusMap.Store(key, &BuiltinTaskStatus{Platform: "Bilibili", RoomID: id, IsPaused: start == "paused"})
		_, err := ControlAnchor(AnchorControlInput{Action: action, Platform: "Bilibili", RoomID: id, Quality: &quality})
		if err == nil {
			cancel()
			t.Fatalf("%s 落盘失败仍返回成功", action)
		}
		req := httptest.NewRequest(http.MethodPost, "/", strings.NewReader(`{"action":"`+action+`","platform":"Bilibili","room_id":"780004","quality":"hd"}`))
		w := httptest.NewRecorder()
		apiRecorderControl(w, req)
		if w.Code != http.StatusInternalServerError {
			cancel()
			t.Fatalf("UI %s 写失败返回 %d", action, w.Code)
		}
		state, _ := builtinTaskStates.Load(key)
		if ctx.Err() != nil || state != start || getBuiltinTaskFlags("Bilibili", id).Quality != "" {
			cancel()
			t.Fatalf("%s 写失败改变了运行状态 %v", action, state)
		}
		cancel()
	}
}
