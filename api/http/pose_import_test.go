package httpapi

import (
	"bytes"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestLocalPoseImport(t *testing.T) {
	dir := t.TempDir()
	t.Setenv("POSE_LEARN_ROOT", dir)
	t.Setenv("DOWNLOADS_ROOT", dir)
	s := New(Options{})
	send := func(host, kind string, data []byte, n int64) int {
		r := httptest.NewRequest(http.MethodPost, "/api/v1/pose_training/import", bytes.NewReader(data))
		r.RemoteAddr = host
		r.Header.Set("Content-Type", "application/octet-stream")
		r.Header.Set("X-Video-Type", kind)
		if n > 0 {
			r.ContentLength = n
		}
		resp := httptest.NewRecorder()
		s.handlePoseImport(resp, r)
		return resp.Code
	}
	const local = "127.0.0.1:8888"
	if send("192.0.2.1:8000", "ts", nil, 0) != 403 || send(local, "../../file", nil, 0) != 415 || send(local, "ts", nil, maxPoseImport+1) != 413 {
		t.Fatal("本机限定、类型或体积校验失败")
	}
	if getDiskFreeSpaceStd(dir) < 11<<30 {
		t.Skip("测试卷空间不足")
	}
	if send(local, "mp4", []byte("not a movie"), 0) != 422 {
		t.Fatal("无效视频应被拒绝")
	}
	for _, tool := range []string{"ffmpeg", "ffprobe"} {
		if _, err := exec.LookPath(tool); err != nil {
			t.Skip("没有视频工具")
		}
	}
	for _, kind := range []string{"ts", "mp4"} {
		path := filepath.Join(dir, "sample."+kind)
		cmd := exec.CommandContext(t.Context(), "ffmpeg", "-v", "error", "-nostdin", "-f", "lavfi", "-i", "color=black:size=160x90:rate=10:duration=21", "-c:v", "mpeg4", "-threads", "1", path)
		if b, err := cmd.CombinedOutput(); err != nil {
			t.Fatalf("生成视频 %v %s", err, b)
		}
		data, err := os.ReadFile(path)
		if err != nil {
			t.Fatal(err)
		}
		if code := send(local, kind, data, 0); code != 200 {
			t.Fatalf("导入 %s 失败 %d", kind, code)
		}
		if code := send(local, kind, data, 0); code != 409 {
			t.Fatal("重复素材未拦截")
		}
	}
	files, _ := os.ReadDir(filepath.Join(dir, "imports"))
	if len(files) != 2 {
		t.Fatal("残留临时文件或丢失上传")
	}
}
