package httpapi

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type learningFixture struct {
	root    string
	handler http.Handler
	token   string
}

func TestPoseLearningModelProgress(t *testing.T) {
	f := newLearningFixture(t)
	f.put(t, "status.json", `{"state":"training","auto_count":13,"auto_dance":2,"trees_done":20,"trees_total":200,"baseline_version":"v12"}`)
	setWorker := func(pid int, state string) {
		b, _ := json.Marshal(map[string]any{"pid": pid, "state": state})
		f.put(t, "worker.json", string(b))
	}
	setWorker(os.Getpid(), "watching")
	p := f.request(t, "GET", "", "", 200)
	if p.TreesDone != 20 || p.TreesTotal != 200 || p.AutoDance != 2 || p.BaselineVersion != "v12" || p.WorkerState != "watching" {
		t.Fatal("训练进度不完整")
	}
	setWorker(os.Getpid()+1, "watching")
	if f.request(t, "GET", "", "", 200).WorkerState != "stopped" {
		t.Fatal("重启后不应误报旧进程")
	}
	setWorker(os.Getpid(), "retry OSError")
	if f.request(t, "GET", "", "", 200).WorkerState != "retry" {
		t.Fatal("未显示重试状态")
	}
}

func newLearningFixture(t *testing.T) learningFixture {
	t.Helper()
	root := setupPoseLogTest(t)
	t.Setenv("POSE_LEARN_ROOT", root)
	s := newTestServer()
	mux := http.NewServeMux()
	s.Register(mux)
	return learningFixture{root, s.Middleware(mux), s.IssueToken()}
}

func (f learningFixture) put(t *testing.T, name, data string) {
	t.Helper()
	if err := os.WriteFile(filepath.Join(f.root, name), []byte(data), 0600); err != nil {
		t.Fatal(err)
	}
}

func (f learningFixture) call(method, query, body, addr string) *httptest.ResponseRecorder {
	r := httptest.NewRequest(method, "/api/v1/pose_training/learning"+query, strings.NewReader(body))
	r.RemoteAddr = addr
	r.Header.Set("X-Forwarded-For", "127.0.0.1")
	if f.token != "" {
		r.Header.Set("Authorization", "Bearer "+f.token)
	}
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, r)
	return w
}

func (f learningFixture) request(t *testing.T, method, query, body string, code int) poseLearningPage {
	t.Helper()
	w := f.call(method, query, body, "[::1]:50001")
	if w.Code != code {
		t.Fatalf("HTTP %d, want %d: %s", w.Code, code, w.Body.String())
	}
	for _, secret := range []string{"model_file", "parity_file", "private-dir", "secret_field", f.root} {
		if strings.Contains(w.Body.String(), secret) {
			t.Fatalf("返回了内部字段 %q", secret)
		}
	}
	var resp struct {
		Data poseLearningPage `json:"data"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	return resp.Data
}

const learningQueue = `[
	{"clip":"片一","sec":0,"label":"dance","prob":0.8},
	{"clip":"片一","sec":8,"label":"none","prob":0.18},
	{"clip":"片二","sec":0,"label":"closeup","prob":0.12}
]`
const learningSave = `{"clip":"片一","sec":0,"label":"gesture"}`

func TestPoseLearningAccess(t *testing.T) {
	f := newLearningFixture(t)
	f.put(t, "queue.json", learningQueue)
	anon := f
	anon.token = ""
	for _, method := range []string{"GET", "POST"} {
		if w := anon.call(method, "", learningSave, "127.0.0.1:50101"); w.Code != 401 {
			t.Fatalf("匿名请求 %s: %d", method, w.Code)
		}
	}
	for _, addr := range []string{"192.0.2.1:35000", "[2001:db8::1]:123", "broken"} {
		w := f.call("GET", "", "", addr)
		if w.Code != 200 || !strings.Contains(w.Body.String(), `"enabled":false`) || strings.Contains(w.Body.String(), "片一") {
			t.Fatalf("非本机连接泄露训练数据: %s", w.Body.String())
		}
		if w := f.call("POST", "", learningSave, addr); w.Code != 403 {
			t.Fatalf("非本机写入 %q: %d", addr, w.Code)
		}
	}
	f.request(t, "DELETE", "", "", 405)
	t.Setenv("POSE_LEARN_ROOT", "")
	if f.request(t, "GET", "", "", 200).Enabled {
		t.Fatal("未配置训练目录时不应启用")
	}
	f.request(t, "POST", "", learningSave, 403)
	if _, err := os.Stat(filepath.Join(f.root, "reviews.json")); !os.IsNotExist(err) {
		t.Fatal("拒绝的请求写入了复核记录")
	}
}

func TestPoseLearningPageAndParity(t *testing.T) {
	f := newLearningFixture(t)
	empty := f.request(t, "GET", "", "", 200)
	if !empty.Enabled || empty.State != "idle" || empty.Items == nil || len(empty.Items) != 0 {
		t.Fatalf("未初始化的队列: %+v", empty)
	}
	f.put(t, "queue.json", learningQueue)
	f.put(t, "reviews.json", `{"片一":{"0":"gesture"},"历史":{"16":"other"}}`)
	f.put(t, "status.json", `{"state":"done","stage":"评估","updated_at":"2026-12-28","accepted":true,"auto_count":5,"review_count":800,"trained_samples":123,"accuracy":0.91,"precision":0.0,"model_file":"private-dir/v2","parity_file":"private-dir/golden","secret_field":"test","baseline":{"accuracy":0.9,"secret_field":"hidden"}}`)
	f.put(t, "parity.json", `{"model_file":"private-dir/v1","passed":true}`)
	p := f.request(t, "GET", "?offset=0&limit=1", "", 200)
	if p.Baseline == nil || p.Baseline.Accuracy == nil || *p.Baseline.Accuracy != 0.9 {
		t.Fatalf("基线数值缺失: %+v", p.Baseline)
	}
	if len(p.Items) != 1 || *p.Items[0].Sec != 8 || p.Items[0].Prob != 0.18 || p.Total != 2 || p.ReviewCount != 2 || p.ReviewedCount != 2 {
		t.Fatalf("先过滤后分页失败: %+v", p)
	}
	if p.ParityPassed || p.Accepted == nil || !*p.Accepted || p.State != "done" || p.Accuracy == nil || *p.Accuracy != 0.91 || p.Precision == nil || *p.Precision != 0 || p.AutoCount != 5 || p.TrainedSamples != 123 {
		t.Fatalf("对账或状态不正确: %+v", p)
	}
	f.put(t, "parity.json", `{"model_file":"private-dir/v2","passed":true}`)
	p = f.request(t, "GET", "?offset=1&limit=1", "", 200)
	if !p.ParityPassed || len(p.Items) != 1 || p.Items[0].Clip != "片二" {
		t.Fatalf("对账或第二页不正确: %+v", p)
	}
	if p = f.request(t, "GET", "?offset=9223372036854775807&limit=9999", "", 200); len(p.Items) != 0 || p.Total != 2 {
		t.Fatalf("超大偏移量: %+v", p)
	}
}

func TestPoseLearningReviewValidation(t *testing.T) {
	f := newLearningFixture(t)
	f.put(t, "queue.json", learningQueue)
	for _, body := range []string{
		`{}`, `{"clip":"片一","label":"dance"}`,
		`{"clip":"片一","sec":-8,"label":"dance"}`, `{"clip":"片一","sec":1,"label":"none"}`,
		`{"clip":"../片一","sec":0,"label":"dance"}`, `{"clip":"片一","sec":0,"label":"unknown"}`,
		`{"clip":"片一","sec":null,"label":"none"}`, strings.Repeat(" ", 17<<10) + learningSave,
	} {
		f.request(t, "POST", "", body, 400)
	}
	f.request(t, "POST", "", `{"clip":"片三","sec":0,"label":"other"}`, 409)
	f.request(t, "POST", "", `{"clip":"片一","sec":24,"label":"none"}`, 409)
	const broken = `{"片一":`
	f.put(t, "reviews.json", broken)
	f.request(t, "POST", "", learningSave, 500)
	if old, _ := os.ReadFile(filepath.Join(f.root, "reviews.json")); string(old) != broken {
		t.Fatal("损坏的复核记录被覆盖")
	}
	f.put(t, "reviews.json", "{}")
	f.put(t, "queue.json", "[]")
	f.request(t, "POST", "", learningSave, 409)
}

func TestPoseLearningConcurrentReviews(t *testing.T) {
	f := newLearningFixture(t)
	f.put(t, "queue.json", learningQueue)
	reqs := []string{learningSave, learningSave, `{"clip":"片一","sec":8,"label":"none"}`, `{"clip":"片二","sec":0,"label":"other"}`}
	start := make(chan struct{})
	replies := make(chan *httptest.ResponseRecorder, len(reqs))
	for _, body := range reqs {
		go func() {
			<-start
			replies <- f.call("POST", "", body, "127.0.0.1:50001")
		}()
	}
	close(start)
	counts := map[int]int{}
	for range reqs {
		w := <-replies
		counts[w.Code]++
		if w.Code == 200 && !strings.Contains(w.Body.String(), `"saved":true`) {
			t.Errorf("响应错误 %s", w.Body.String())
		}
	}
	if counts[200] != 3 || counts[409] != 1 {
		t.Fatalf("并发复核返回状态数: %v", counts)
	}
	f.request(t, "POST", "", `{"clip":"片一","sec":0,"label":"dance"}`, 409)
	page := f.request(t, "GET", "", "", 200)
	if page.Total != 0 || page.ReviewedCount != 3 {
		t.Fatalf("记录未生效: %+v", page)
	}
	var saved poseReviews
	data, err := os.ReadFile(filepath.Join(f.root, "reviews.json"))
	if err != nil || json.Unmarshal(data, &saved) != nil || saved["片一"]["0"] != "gesture" || saved["片一"]["8"] != "none" || saved["片二"]["0"] != "other" {
		t.Fatalf("复核结果被覆盖或丢失: %s, %v", data, err)
	}
}
