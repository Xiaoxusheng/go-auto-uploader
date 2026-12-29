// pose-scan：批量对 frames/<clip>/f_*.jpg 跑姿态推理，输出每秒语义特征 JSON，
// 供 metrics -pose 在评估中应用姿态门（Go 全链路，替代 Python 模拟）。
//
// 用法：
//
//	hleval pose-scan -frames <frames根目录> -out pose_features.json [-dll ...] [-model ...]
//
// frames 根目录下每个子目录 = 一个 clip（目录名即 clip 名），f_%04d.jpg = 1fps 帧。
// 输出格式：{"<clip>": {"fps":1, "feats": [[vis,face,ext,aspect,det] 每秒一行]}}
package main

import (
	"flag"
	"fmt"
	"image"
	"image/jpeg"
	"os"
	"path/filepath"
)

func cmdPoseScan(args []string) {
	fs := flag.NewFlagSet("pose-scan", flag.ExitOnError)
	framesRoot := fs.String("frames", "", "帧根目录（子目录=clip，f_%04d.jpg=1fps 帧）")
	dllPath := fs.String("dll", "onnxruntime.dll", "onnxruntime.dll 路径")
	modelPath := fs.String("model", "yolov8n-pose.onnx", "姿态 ONNX 模型路径")
	out := fs.String("out", "pose_features.json", "输出 JSON")
	_ = fs.Parse(args)
	if *framesRoot == "" || *out == "" {
		fmt.Fprintln(os.Stderr, "pose-scan: 需要 -frames 与 -out")
		os.Exit(2)
	}
	if err := runPoseScan(*framesRoot, *out, *dllPath, *modelPath); err != nil {
		fmt.Fprintln(os.Stderr, "pose-scan:", err)
		os.Exit(1)
	}
}

func runPoseScan(framesRoot, out, dll, model string) error {
	cache, err := riLoadPoseFeats(out)
	if err != nil {
		return err
	}
	entries, err := os.ReadDir(framesRoot)
	if err != nil {
		return fmt.Errorf("读目录失败: %w", err)
	}
	det := riDetector{dll: dll, model: model}
	defer det.close()
	added, failed := 0, 0
	for _, e := range entries {
		if !e.IsDir() {
			continue
		}
		name := e.Name()
		if _, done := cache.entries[name]; done {
			continue
		}
		dir := filepath.Join(framesRoot, name)
		if riExtractIncomplete(dir) {
			fmt.Fprintf(os.Stderr, "%s: 抽帧未完成\n", name)
			failed++
			continue
		}
		files, err := riFrameList(dir)
		if err != nil {
			return err
		}
		if len(files) == 0 {
			continue
		}
		feats, err := riInferFrames(files, det.detect)
		if err != nil {
			if det.initErr != nil {
				return err
			}
			fmt.Fprintf(os.Stderr, "%s: %v\n", name, err)
			failed++
			continue
		}
		if err := cache.put(name, feats); err != nil {
			return err
		}
		added++
		fmt.Printf("%s: %d 秒\n", name, len(feats))
	}
	if added > 0 || (cache.file.info == nil && failed == 0) {
		if err := cache.save(); err != nil {
			return err
		}
	}
	if failed > 0 {
		return fmt.Errorf("新增 %d 片，%d 片失败未写入，待重试", added, failed)
	}
	fmt.Printf("pose-scan 完成 → %s（%d 片）\n", out, len(cache.entries))
	return nil
}

func loadFrameImage(p string) (image.Image, error) {
	f, err := os.Open(p)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	return jpeg.Decode(f)
}
