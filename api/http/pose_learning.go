package httpapi

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"

	"upload/internal/fsutil"
)

// 训练工具和人工复核分别写 queue.json、reviews.json，只共享已原子发布的快照。
type poseReviewWindow struct {
	Clip  string  `json:"clip"`
	Sec   *int    `json:"sec"` // 零秒是有效起点，缺失秒数不可当零处理。
	Label string  `json:"label"`
	Prob  float64 `json:"prob"`
}

type poseReviews map[string]map[string]string

type poseLearningMetrics struct {
	Precision *float64 `json:"precision,omitempty"`
	Recall    *float64 `json:"recall,omitempty"`
	F1        *float64 `json:"f1,omitempty"`
	Accuracy  *float64 `json:"accuracy,omitempty"`
}

type poseLearningStatus struct {
	State           string               `json:"state"`
	Stage           string               `json:"stage"`
	Message         string               `json:"message"`
	UpdatedAt       string               `json:"updated_at"`
	AutoCount       int                  `json:"auto_count"`
	AutoDance       int                  `json:"auto_dance"`
	TreesDone       int                  `json:"trees_done"`
	TreesTotal      int                  `json:"trees_total"`
	BaselineVersion string               `json:"baseline_version,omitempty"`
	TrainedSamples  int                  `json:"trained_samples"`
	Accepted        *bool                `json:"accepted,omitempty"`
	Baseline        *poseLearningMetrics `json:"baseline,omitempty"`
	poseLearningMetrics
}

type poseLearningPage struct {
	poseLearningStatus
	Enabled       bool               `json:"enabled"`
	Items         []poseReviewWindow `json:"items"`
	Total         int                `json:"total"`
	ReviewCount   int                `json:"review_count"`
	ReviewedCount int                `json:"reviewed_count"`
	ParityPassed  bool               `json:"parity_passed"`
	WorkerState   string             `json:"worker_state,omitempty"`
}

// 只取 TCP 对端，不从代理请求头推断本机身份。上层仍要求登录。
func poseLearningRoot(r *http.Request) string {
	host, _, err := net.SplitHostPort(r.RemoteAddr)
	if err != nil || !net.ParseIP(host).IsLoopback() {
		return ""
	}
	return strings.TrimSpace(os.Getenv("POSE_LEARN_ROOT"))
}

func (w poseReviewWindow) valid() bool {
	if !filepath.IsLocal(w.Clip) || w.Clip == "." || strings.ContainsAny(w.Clip, "/\\:\x00\r\n") ||
		w.Sec == nil || *w.Sec < 0 || *w.Sec%8 != 0 || w.Prob < 0 || w.Prob > 1 {
		return false
	}
	switch w.Label {
	case "dance", "gesture", "none", "closeup", "other":
		return true
	}
	return false
}

// 文件名均由服务端固定。首轮训练前允许缺文件，损坏的旧标签必须保留并报错。
func readLearningFile(root *os.Root, name string, v any) error {
	b, err := root.ReadFile(name)
	if errors.Is(err, os.ErrNotExist) {
		return nil
	}
	if err != nil {
		return err
	}
	return json.Unmarshal(b, v)
}

func readPoseReviews(root *os.Root) ([]poseReviewWindow, poseReviews, error) {
	pending := []poseReviewWindow{}
	reviews := make(poseReviews)
	if err := readLearningFile(root, "reviews.json", &reviews); err != nil || reviews == nil {
		return nil, nil, errors.New("复核记录不可读")
	}
	if err := readLearningFile(root, "queue.json", &pending); err != nil || pending == nil {
		return nil, nil, errors.New("复核队列不可读")
	}
	for _, item := range pending {
		if !item.valid() {
			return nil, nil, errors.New("复核队列中有无效的时间窗")
		}
	}
	// Python 重新筛选队列之前，刚保存的窗口也应立即消失。
	pending = slices.DeleteFunc(pending, func(item poseReviewWindow) bool {
		_, saved := reviews[item.Clip][strconv.Itoa(*item.Sec)]
		return saved
	})
	return pending, reviews, nil
}

func poseLearningList(root *os.Root, offset, limit int) (poseLearningPage, error) {
	var page poseLearningPage
	var status struct {
		poseLearningStatus
		ModelFile string `json:"model_file"`
	}
	status.State = "idle"
	if err := readLearningFile(root, "status.json", &status); err != nil {
		return page, err
	}
	page.poseLearningStatus = status.poseLearningStatus
	// 重启时不能把上次运行留下的监听记录当作当前服务的状态。
	var worker struct {
		PID   int    `json:"pid"`
		State string `json:"state"`
	}
	if err := readLearningFile(root, "worker.json", &worker); err != nil {
		page.WorkerState = "unknown"
	} else if worker.State != "" {
		fi, err := root.Stat("worker.json")
		switch {
		case worker.PID != os.Getpid() || worker.State == "stopped":
			page.WorkerState = "stopped"
		case err != nil || time.Since(fi.ModTime()) > 90*time.Second:
			page.WorkerState = "unknown"
		case strings.HasPrefix(worker.State, "retry"):
			page.WorkerState = "retry"
		case worker.State == "watching":
			page.WorkerState = "watching"
		}
	}
	if status.ModelFile != "" {
		var parity struct {
			Passed    bool   `json:"passed"`
			ModelFile string `json:"model_file"`
		}
		if err := readLearningFile(root, "parity.json", &parity); err != nil {
			return page, err
		}
		page.ParityPassed = parity.Passed && parity.ModelFile == status.ModelFile
	}
	pending, reviews, err := readPoseReviews(root)
	if err != nil {
		return page, err
	}
	for _, labels := range reviews {
		page.ReviewedCount += len(labels)
	}
	page.Enabled = true
	page.Total, page.ReviewCount = len(pending), len(pending)
	if limit < 1 || limit > 100 {
		limit = 20
	}
	start := min(max(offset, 0), len(pending))
	page.Items = pending[start:min(start+limit, len(pending))]
	return page, nil
}

var poseReviewMu sync.Mutex
var errPoseReviewStale = errors.New("此窗口已复核或队列已更新，请刷新后重试")

func savePoseReview(root *os.Root, req poseReviewWindow) error {
	poseReviewMu.Lock()
	defer poseReviewMu.Unlock()
	pending, reviews, err := readPoseReviews(root)
	if err != nil {
		return err
	}
	if !slices.ContainsFunc(pending, func(w poseReviewWindow) bool {
		return w.Clip == req.Clip && *w.Sec == *req.Sec
	}) {
		return errPoseReviewStale
	}
	if reviews[req.Clip] == nil {
		reviews[req.Clip] = make(map[string]string)
	}
	reviews[req.Clip][strconv.Itoa(*req.Sec)] = req.Label
	b, err := json.Marshal(reviews)
	if err != nil {
		return err
	}
	return fsutil.AtomicWrite(filepath.Join(root.Name(), "reviews.json"), b, 0600)
}

func (s *Server) handlePoseLearning(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	if r.Method != http.MethodGet && r.Method != http.MethodPost {
		s.sendJSONError(w, r, http.StatusMethodNotAllowed, "只支持 GET 和 POST")
		return
	}
	dir := poseLearningRoot(r)
	if dir == "" {
		if r.Method == http.MethodGet {
			s.sendJSONSuccess(w, r, map[string]bool{"enabled": false})
		} else {
			s.sendJSONError(w, r, http.StatusForbidden, "当前连接未启用本机训练")
		}
		return
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		s.sendJSONError(w, r, http.StatusServiceUnavailable, "训练目录暂不可用")
		return
	}
	defer root.Close()
	if r.Method == http.MethodGet {
		q := r.URL.Query()
		offset, _ := strconv.Atoi(q.Get("offset"))
		limit, _ := strconv.Atoi(q.Get("limit"))
		page, err := poseLearningList(root, offset, limit)
		if err != nil {
			s.sendJSONError(w, r, http.StatusInternalServerError, "训练进度或复核记录不可读")
			return
		}
		s.sendJSONSuccess(w, r, page)
		return
	}
	var req poseReviewWindow
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := s.parseEncryptedRequest(r, &req); err != nil || !req.valid() {
		s.sendJSONError(w, r, http.StatusBadRequest, "请提供有效的片名、8 秒窗口起点和复核标签")
		return
	}
	if err := savePoseReview(root, req); errors.Is(err, errPoseReviewStale) {
		s.sendJSONError(w, r, http.StatusConflict, err.Error())
	} else if err != nil {
		s.sendJSONError(w, r, http.StatusInternalServerError, "无法保存本次复核，原有记录未改动")
	} else {
		s.sendJSONSuccess(w, r, map[string]bool{"saved": true})
	}
}
