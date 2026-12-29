package httpapi

import (
	"context"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"os"
	"path/filepath"
	"sync"
	"time"

	"upload/internal/fsutil"
)

const poseCleanupPeriod = 24 * time.Hour

type poseCleanupSettings struct {
	Enabled    bool               `json:"enabled"`
	KeepDays   int                `json:"keep_days"`
	NextRun    time.Time          `json:"next_run"`
	LastRun    *time.Time         `json:"last_run,omitempty"`
	LastResult *poseCleanupResult `json:"last_result,omitempty"`
	LastError  string             `json:"last_error,omitempty"`
}

type poseCleanupStatus struct {
	poseCleanupSettings
	Available bool `json:"available"`
	Running   bool `json:"running"`
}

// 规则仅属于当前训练目录，不进入录制配置。没有规则时始终关闭，普通轮询不触发删除。
type poseCleanupManager struct {
	mu          sync.Mutex
	cancel      context.CancelFunc
	previewDays int
	previewAt   time.Time
}

func validCleanupDays(n int) bool { return n >= 7 && n <= 3650 }

func poseCleanupAvailable() bool {
	for _, p := range []string{poseDownloadsRoot(), filepath.Join(poseTrainRoot, "_pose_pilot", "frames")} {
		st, err := os.Lstat(p)
		if err != nil || !st.IsDir() {
			return false
		}
	}
	return true
}

func cleanupSettingsPath() string {
	return filepath.Join(poseTrainRoot, "pose_cleanup.json")
}

func readCleanupSettings() (poseCleanupSettings, error) {
	b, err := os.ReadFile(cleanupSettingsPath())
	if errors.Is(err, os.ErrNotExist) {
		return poseCleanupSettings{KeepDays: 90}, nil
	}
	var cfg poseCleanupSettings
	if err != nil || json.Unmarshal(b, &cfg) != nil || !validCleanupDays(cfg.KeepDays) || (cfg.Enabled && cfg.NextRun.IsZero()) {
		return poseCleanupSettings{}, errors.New("清理设置无法读取，已暂停自动清理")
	}
	return cfg, nil
}

func writeCleanupSettings(cfg poseCleanupSettings) error {
	b, err := json.MarshalIndent(cfg, "", "  ")
	if err != nil {
		return err
	}
	return fsutil.AtomicWrite(cleanupSettingsPath(), b, 0600)
}

func (s *Server) handlePoseCleanup(w http.ResponseWriter, r *http.Request) {
	var req struct {
		Enabled   *bool `json:"enabled"`
		KeepDays  int   `json:"keep_days"`
		Confirmed bool  `json:"confirmed"`
	}
	switch r.Method {
	case http.MethodGet:
	case http.MethodPost:
		r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
		if err := s.parseEncryptedRequest(r, &req); err != nil || req.Enabled == nil || !validCleanupDays(req.KeepDays) {
			s.sendJSONError(w, r, http.StatusBadRequest, "请指定开关和 7 至 3650 天的保留时间")
			return
		}
	default:
		s.sendJSONError(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	m := &s.poseCleanup
	m.mu.Lock()
	defer m.mu.Unlock()
	cfg, err := readCleanupSettings()
	if err != nil {
		s.sendJSONError(w, r, http.StatusInternalServerError, err.Error())
		return
	}
	available := poseCleanupAvailable()
	if req.Enabled != nil {
		if *req.Enabled {
			if !available || m.cancel != nil || !req.Confirmed || m.previewDays != req.KeepDays || time.Since(m.previewAt) > 15*time.Minute {
				s.sendJSONError(w, r, http.StatusConflict, "请确认训练目录可用，在清理空闲时重新预览并确认同一保留时间")
				return
			}
			cfg.NextRun = time.Now().Add(poseCleanupPeriod)
		} else {
			if m.cancel != nil {
				m.cancel()
			}
			cfg.NextRun = time.Time{}
		}
		cfg.Enabled, cfg.KeepDays = *req.Enabled, req.KeepDays
		if err := writeCleanupSettings(cfg); err != nil {
			s.sendJSONError(w, r, http.StatusInternalServerError, "无法保存自动清理设置")
			return
		}
		m.previewDays = 0
	}
	s.sendJSONSuccess(w, r, poseCleanupStatus{cfg, available, m.cancel != nil})
}

func (s *Server) handlePoseCleanupPreview(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		s.sendJSONError(w, r, http.StatusMethodNotAllowed, "Method not allowed")
		return
	}
	var req struct {
		KeepDays int `json:"keep_days"`
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	if err := s.parseEncryptedRequest(r, &req); err != nil || !validCleanupDays(req.KeepDays) {
		s.sendJSONError(w, r, http.StatusBadRequest, "保留时间应为 7 至 3650 天")
		return
	}
	m := &s.poseCleanup
	m.mu.Lock()
	if m.cancel != nil || !poseCleanupAvailable() {
		m.mu.Unlock()
		s.sendJSONError(w, r, http.StatusConflict, "清理正在运行或训练目录不可用")
		return
	}
	ctx, cancel := context.WithTimeout(r.Context(), 5*time.Minute)
	defer cancel()
	m.cancel = cancel
	m.previewDays = 0
	m.mu.Unlock()
	result, err := scanPoseCleanup(ctx, poseTrainRoot, poseDownloadsRoot(), req.KeepDays, false)
	m.mu.Lock()
	m.cancel = nil
	if err == nil && ctx.Err() == nil {
		m.previewDays, m.previewAt = req.KeepDays, time.Now()
	}
	m.mu.Unlock()
	if err != nil || ctx.Err() != nil {
		s.sendJSONError(w, r, http.StatusConflict, "预览未完成，请检查原片目录、标注和姿态特征文件")
		return
	}
	s.sendJSONSuccess(w, r, result)
}

func (m *poseCleanupManager) loop(ctx context.Context) {
	ticker := time.NewTicker(time.Minute)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case now := <-ticker.C:
			if err := m.runIfDue(ctx, now); err != nil {
				log.Printf("[POSE-CLEANUP] %v", err)
			}
		}
	}
}

// 执行前先持久化下次时间，避免异常退出后反复执行。扫描期间允许关停。
func (m *poseCleanupManager) runIfDue(parent context.Context, now time.Time) error {
	m.mu.Lock()
	cfg, err := readCleanupSettings()
	if err != nil || m.cancel != nil || !cfg.Enabled || now.Before(cfg.NextRun) || parent.Err() != nil {
		m.mu.Unlock()
		return err
	}
	if !poseCleanupAvailable() {
		m.mu.Unlock()
		return nil
	}
	cfg.NextRun = now.Add(poseCleanupPeriod)
	if err := writeCleanupSettings(cfg); err != nil {
		m.mu.Unlock()
		return errors.New("下次执行时间写入失败，本次未清理")
	}
	ctx, cancel := context.WithTimeout(parent, 30*time.Minute)
	defer cancel()
	m.cancel = cancel
	m.previewDays = 0
	m.mu.Unlock()

	result, scanErr := scanPoseCleanup(ctx, poseTrainRoot, poseDownloadsRoot(), cfg.KeepDays, true)
	if result.DeletedFrames > 0 {
		// 清理不改动 clips_config，须单独使缩略图缓存失效。
		poseClipsMu.Lock()
		poseClipsCache.clips = nil
		poseClipsMu.Unlock()
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	m.cancel = nil
	// 若用户在运行中关闭清理，保留其最新设置。
	latest, err := readCleanupSettings()
	if err != nil {
		return err
	}
	latest.LastRun, latest.LastResult = &now, &result
	latest.LastError = ""
	if scanErr != nil || ctx.Err() != nil {
		latest.LastError = "清理中断，已停止删除，请检查目录、标注和特征文件"
	}
	if err := writeCleanupSettings(latest); err != nil {
		return errors.New("清理结果未能保存")
	}
	if latest.LastError != "" {
		return errors.New(latest.LastError)
	}
	log.Printf("[POSE-CLEANUP] 清理 %d 张过期图片，释放 %d 字节", result.DeletedFrames, result.DeletedBytes)
	return nil
}
