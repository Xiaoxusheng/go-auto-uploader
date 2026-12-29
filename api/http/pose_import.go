package httpapi

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"upload/internal/app"
	"upload/internal/procutil"
)

const maxPoseImport = 2 << 30

// 只接受普通登录的本机原始视频流，前端文件名不参与落盘路径。
var poseImportSlot = make(chan struct{}, 1)

func (s *Server) handlePoseImport(w http.ResponseWriter, r *http.Request) {
	fail := func(code int, msg string) { s.sendJSONError(w, r, code, msg) }
	if r.Method != http.MethodPost {
		fail(405, "请使用 POST")
		return
	}
	if poseLearningRoot(r) == "" || app.AppCfg().EnableEncryption {
		fail(403, "当前实例未开放本机视频导入")
		return
	}
	kind := r.Header.Get("X-Video-Type")
	if (kind != "ts" && kind != "mp4") || r.Header.Get("Content-Type") != "application/octet-stream" {
		fail(415, "仅支持 TS 和 MP4 视频")
		return
	}
	if r.ContentLength <= 0 || r.ContentLength > maxPoseImport {
		fail(413, "请选择大小不超过 2 GiB 的非空视频")
		return
	}
	select {
	case poseImportSlot <- struct{}{}:
		defer func() { <-poseImportSlot }()
	default:
		fail(409, "上一个视频仍在导入")
		return
	}
	dir := filepath.Join(poseDownloadsRoot(), "imports")
	if os.MkdirAll(dir, 0700) != nil || cleanupCheckDir(dir) != nil {
		fail(503, "导入目录不可用")
		return
	}
	if getDiskFreeSpaceStd(dir) < (10<<30)+r.ContentLength {
		fail(507, "导入后须保留 10 GiB 磁盘空间")
		return
	}
	f, err := os.CreateTemp(dir, "incoming-*.part")
	if err != nil {
		fail(500, "无法创建临时文件")
		return
	}
	defer os.Remove(f.Name())
	hash := sha256.New()
	n, err := io.Copy(io.MultiWriter(f, hash), http.MaxBytesReader(w, r.Body, maxPoseImport))
	if closeErr := f.Close(); err != nil || closeErr != nil || n != r.ContentLength {
		fail(400, "视频传输不完整")
		return
	}
	if !poseImportVideoOK(r.Context(), f.Name(), kind) {
		fail(422, "视频格式或时长无效，请选择至少 20 秒的 TS 或 MP4 视频")
		return
	}
	prefix := fmt.Sprintf("upload-%x_", hash.Sum(nil)[:16])
	files, err := os.ReadDir(dir)
	if err != nil {
		fail(500, "无法检查导入目录")
		return
	}
	for _, file := range files {
		if strings.HasPrefix(file.Name(), prefix) {
			fail(409, "该视频已导入，无需重复添加")
			return
		}
	}
	name := prefix + time.Now().Format("2006-01-02_15-04-05") + "_000." + kind
	if r.Context().Err() != nil || os.Rename(f.Name(), filepath.Join(dir, name)) != nil {
		fail(500, "视频未能保存")
		return
	}
	s.sendJSONSuccess(w, r, map[string]bool{"queued": true})
}

func poseImportVideoOK(ctx context.Context, path, kind string) bool {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	format := map[string]string{"ts": "mpegts", "mp4": "mov"}[kind]
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-format_whitelist", format,
		"-select_streams", "v:0", "-show_entries", "stream=width,height:format=duration", "-of", "json", "-i", path)
	procutil.HideWindow(cmd)
	output, err := cmd.Output()
	var info struct {
		Streams []struct{ Width, Height int }
		Format  struct{ Duration string }
	}
	if err != nil || json.Unmarshal(output, &info) != nil || len(info.Streams) != 1 {
		return false
	}
	duration, err := strconv.ParseFloat(info.Format.Duration, 64)
	return err == nil && duration >= 20 && info.Streams[0].Width > 0 && info.Streams[0].Height > 0
}
