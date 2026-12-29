package posecache

import (
	"context"
	"encoding/json"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"testing"
	"time"

	"upload/internal/procutil"
)

func TestReadScan(t *testing.T) {
	dir := t.TempDir()
	train := filepath.Join(dir, "train")
	learn := filepath.Join(dir, "learning")
	dl := filepath.Join(dir, "downloads")
	t.Setenv("POSE_TRAIN_ROOT", train)
	t.Setenv("POSE_LEARN_ROOT", learn)
	t.Setenv("DOWNLOADS_ROOT", dl)
	write := func(name, body string) {
		t.Helper()
		if err := os.MkdirAll(filepath.Dir(name), 0700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(name, []byte(body), 0600); err != nil {
			t.Fatal(err)
		}
	}
	src := filepath.Join(dl, "甲", "场次", "片.ts")
	frame := filepath.Join(train, "_pose_pilot", "frames", "片", "f_0001.jpg")
	second := filepath.Join(filepath.Dir(frame), "f_0002.jpg")
	inbox := filepath.Join(learn, "inbox.json")
	features := filepath.Join(train, "pose_features_go.json")
	const row = `{"fps":1,"feats":[[0.8,0.06,0.9,0.35,1],[0,0,0,0,0]]}`
	const good = `{"片":` + row + `}`
	write(src, "sample")
	write(frame, "frame")
	write(second, "frame")
	write(inbox, `["片"]`)
	write(features, good)
	_, _, err := FeatureData(train, "片")
	before := Current()
	if err != nil || before == nil {
		t.Fatalf("索引未建立 %v", err)
	}
	s := ReadScan(src, 2)
	if len(s) != 2 || !s[0].Detected || s[0].VisRatio != .8 || s[0].FaceFrac != .06 ||
		s[0].ExtH != .9 || s[0].Aspect != .35 || s[0].HasKpts || s[1].Detected || Current() != before {
		t.Fatal("缓存格式或索引复用错误")
	}
	if len(ReadScan(src, 4)) != 2 || ReadScan(src, 5) != nil || ReadScan(src, 0) != nil {
		t.Fatal("时长范围错误")
	}
	for _, data := range []string{`{}`, `{"片":null}`, `{"片":` + row + `,"片":` + row + `}`,
		strings.Replace(good, `"fps":1`, `"fps":5`, 1),
		strings.Replace(good, "0.8", "null", 1), strings.Replace(good, "0.8", "-1", 1),
		strings.Replace(good, "0.35,1", "0.35,2", 1), strings.Replace(good, "0.35,1", "0.35", 1),
		strings.Replace(good, "0.35,1", "0.35,1,0", 1), `{"片":`} {
		write(features, data)
		if ReadScan(src, 2) != nil {
			t.Fatalf("误用异常特征 %s", data)
		}
	}
	write(features, good)
	for _, data := range []string{`[]`, `["片","片"]`, `{}`} {
		write(inbox, data)
		if ReadScan(src, 2) != nil {
			t.Fatal("未登记或重复登记仍命中")
		}
	}
	write(inbox, `["片"]`)
	other := filepath.Join(dir, "outside", "片.ts")
	write(other, "foreign")
	if ReadScan(other, 2) != nil {
		t.Fatal("复用越界文件")
	}
	conflict := filepath.Join(dl, "乙", "片.mp4")
	write(conflict, "other")
	if ReadScan(src, 2) != nil {
		t.Fatal("同名文件误用")
	}
	if err := os.Remove(conflict); err != nil {
		t.Fatal(err)
	}
	link := filepath.Join(dl, "乙", "片.ts")
	if err := os.Symlink(other, link); err == nil {
		if ReadScan(link, 2) != nil || ReadScan(src, 2) != nil {
			t.Fatal("符号链接误用")
		}
		if err := os.Remove(link); err != nil {
			t.Fatal(err)
		}
	}
	if ReadScan(src, 2) == nil {
		t.Fatal("移除冲突后应恢复命中")
	}
	gap := filepath.Join(filepath.Dir(frame), "f_0003.jpg")
	if err := os.Rename(second, gap); err != nil {
		t.Fatal(err)
	}
	if ReadScan(src, 2) != nil {
		t.Fatal("缺帧特征不能复用")
	}
	if err := os.Rename(gap, second); err != nil {
		t.Fatal(err)
	}
	old := time.Now().Add(-time.Minute)
	if err := os.Chtimes(frame, old, old); err != nil {
		t.Fatal(err)
	}
	if ReadScan(src, 2) != nil {
		t.Fatal("抽帧早于原片，不能复用")
	}
	write(frame, "fresh")
	write(features, good)
	write(filepath.Join(filepath.Dir(frame), ".extracting"), "")
	if ReadScan(src, 2) != nil {
		t.Fatal("不能复用正在抽帧的片段")
	}
}

// 仅显式设置测试根目录时读取真实实例。只输出合计，不读取标签或改动文件。
func TestReadScanLocal(t *testing.T) {
	root := os.Getenv("POSE_TEST_LOCAL_SCAN")
	if root == "" {
		t.Skip("未指定本机目录")
	}
	dl := filepath.Join(root, "downloads")
	learn := filepath.Join(root, "learning")
	train := filepath.Join(filepath.Dir(root), "train")
	t.Setenv("POSE_TRAIN_ROOT", train)
	t.Setenv("POSE_LEARN_ROOT", learn)
	t.Setenv("DOWNLOADS_ROOT", dl)
	var clips []string
	b, e := os.ReadFile(filepath.Join(learn, "inbox.json"))
	if e != nil || json.Unmarshal(b, &clips) != nil {
		t.Fatal("登记列表不可用")
	}
	paths, e := filepath.Glob(filepath.Join(dl, "*", "*", "*.ts"))
	if e != nil {
		t.Fatal("读取目录失败")
	}
	known := map[string]bool{}
	for _, stem := range clips {
		known[stem] = true
	}
	eligible, hit := 0, 0
	probe, _ := exec.LookPath("ffprobe")
	checked, matched := 0, 0
	begin := time.Now()
	for _, src := range paths {
		name := strings.TrimSuffix(filepath.Base(src), ".ts")
		if !known[name] {
			continue
		}
		frames, _ := filepath.Glob(filepath.Join(train, "_pose_pilot", "frames", name, "f_*.jpg"))
		if len(frames) == 0 {
			continue
		}
		eligible++
		if len(ReadScan(src, len(frames))) == len(frames) {
			hit++
		}
		if probe != "" && eligible%20 == 1 {
			ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
			cmd := exec.CommandContext(ctx, probe, "-v", "quiet", "-protocol_whitelist", "file", "-f", "mpegts", "-show_entries", "format=duration", "-of", "csv=p=0", src)
			procutil.HideWindow(cmd)
			out, err := cmd.Output()
			cancel()
			if err != nil {
				continue
			}
			sec, err := strconv.ParseFloat(strings.TrimSpace(string(out)), 64)
			if err != nil || sec <= 0 {
				continue
			}
			checked++
			if len(ReadScan(src, int(math.Ceil(sec)))) == len(frames) {
				matched++
			}
		}
	}
	t.Logf("files=%d eligible=%d hits=%d elapsed=%s", len(paths), eligible, hit, time.Since(begin))
	t.Logf("probe samples=%d matches=%d", checked, matched)
	if hit == 0 {
		t.Fatal("无可复用样本")
	}
}
