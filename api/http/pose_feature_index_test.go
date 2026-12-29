package httpapi

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"upload/internal/posecache"
)

func setupPoseFeatureFile(t *testing.T) string {
	t.Helper()
	previous := poseTrainRoot
	poseTrainRoot = t.TempDir()
	t.Cleanup(func() {
		poseTrainRoot = previous
	})
	return filepath.Join(poseTrainRoot, "pose_features_go.json")
}

func TestPoseFeatureData(t *testing.T) {
	path := setupPoseFeatureFile(t)
	if poseCountFeatures() != 0 {
		t.Fatal("缺失特征文件应显示零片")
	}
	for _, data := range []string{
		`{}`,
		`{"主播🍒":{"fps":1,"feats":[]},"a":null,"转义\"名":[1,2,3],"主播\ud83c\udf52":{"fps":2}}`,
		" {\r\n \"片一\" \t: \r\n { \"fps\": 1, \"feats\": [ [0,1,2,3,4] ] },\r\n" +
			" \"片二\" : \"" + strings.Repeat("长", 30000) + "\",\n\"片三\" : 42\n } \r\n",
	} {
		if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		var want map[string]json.RawMessage
		if err := json.Unmarshal([]byte(data), &want); err != nil {
			t.Fatal(err)
		}
		if count := poseCountFeatures(); count != len(want) {
			t.Fatalf("计数=%d，期望 %d", count, len(want))
		}
		cached := posecache.Current()
		for clip, expected := range want {
			count, raw, err := poseFeatureData(clip)
			if err != nil || count != len(want) || !bytes.Equal(raw, expected) {
				t.Fatalf("片 %q 字节范围错误，长度 %d/%d，err=%v", clip, len(raw), len(expected), err)
			}
		}
		if count, raw, err := poseFeatureData("不存在"); err != nil || raw != nil || count != len(want) {
			t.Fatalf("缺失片应返回空特征并保留计数: %d %v", count, err)
		}
		if cached == nil || cached != posecache.Current() {
			t.Fatal("计数与单片读取应共用同一份索引，包括空对象")
		}
	}
}

func TestPoseFeatureFileReplacement(t *testing.T) {
	path := setupPoseFeatureFile(t)
	stamp := time.Now().Truncate(time.Second)
	write := func(name, data string, at time.Time) {
		t.Helper()
		if err := os.WriteFile(name, []byte(data), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.Chtimes(name, at, at); err != nil {
			t.Fatal(err)
		}
	}
	write(path, `{"旧":1}`, stamp)
	if poseCountFeatures() != 1 {
		t.Fatal("初次建索引失败")
	}
	write(path+".tmp", `{"新":2}`, stamp)
	if err := os.Rename(path+".tmp", path); err != nil {
		t.Fatal(err)
	}
	check := func(key, expected string) {
		t.Helper()
		_, raw, err := poseFeatureData(key)
		if err != nil || string(raw) != expected {
			t.Fatalf("片 %q 期望 %q，得到 %q，err=%v", key, expected, raw, err)
		}
	}
	check("旧", "")
	check("新", "2")
	write(path, `{"改":3}`, stamp.Add(time.Minute))
	check("改", "3")
	write(path, `{"改":3000}`, stamp.Add(time.Minute))
	check("改", "3000")
	for _, bad := range []string{`{"改":3`, `{"改":`, `[]`, `{} {}`, `{} x`} {
		write(path, bad, stamp)
		if n, raw, err := poseFeatureData("改"); err == nil || n != 0 || raw != nil || posecache.Current() != nil {
			t.Fatalf("残缺或非法文件不能发布索引: %q", bad)
		}
	}
	write(path, `{"恢复":42}`, stamp)
	check("恢复", "42")
}

func TestPoseFeatureParallelRead(t *testing.T) {
	path := setupPoseFeatureFile(t)
	if err := os.WriteFile(path, []byte(`{"甲":1,"乙":22}`), 0o600); err != nil {
		t.Fatal(err)
	}
	var wg sync.WaitGroup
	for range 10 {
		wg.Go(func() {
			n, raw, err := poseFeatureData("乙")
			if err != nil || n != 2 || string(raw) != "22" {
				t.Errorf("并发读取异常: %d, %s, %v", n, raw, err)
			}
		})
	}
	wg.Wait()
}

func TestPoseFeatureClipResponse(t *testing.T) {
	setupPoseLogTest(t)
	path := setupPoseFeatureFile(t)
	data := `{"测试":{"fps":1,"feats":[[0.8,0.09,1,2,1]]}}`
	if err := os.WriteFile(path, []byte(data), 0o600); err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodGet, "/api/v1/pose_training/clip?clip="+url.QueryEscape("测试"), nil)
	rec := httptest.NewRecorder()
	new(Server).handlePoseTrainingClip(rec, req)
	var resp struct {
		Code int
		Data struct {
			FPS     int
			Feats   [][5]float64
			Windows []map[string]any
		}
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Code != 200 || resp.Data.FPS != 1 || len(resp.Data.Feats) != 1 || resp.Data.Feats[0][0] != .8 ||
		len(resp.Data.Windows) != 1 || resp.Data.Windows[0]["det"] != float64(1) {
		t.Fatalf("单片详情丢失特征或窗口判定: %+v", resp)
	}
}
