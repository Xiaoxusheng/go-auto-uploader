//go:build cgo

// 姿态门段级过滤（cgo 实现）：对候选段抽帧跑姿态，按段保留/丢弃。
package pose

import (
	"bufio"
	"context"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"log"
	"net/textproto"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"

	"upload/internal/procutil"
)

// SecondaryEnabled 由本机启动器或服务器环境显式开启。
func SecondaryEnabled() bool { return os.Getenv("UPLOADER_POSE_SECONDARY") == "1" }

// GateOptions 段级过滤参数（与 highlight.PoseGateParams 字段对应）。
type GateOptions struct {
	DetMin float64
	// FPS 段内抽帧率。默认 5：奈奎斯特 2.5Hz，覆盖舞曲节拍 1.7~2.3Hz，
	// 为将来节拍耦合特征免重抽（1fps 的奈奎斯特只有 0.5Hz，看不到节拍）。
	// vis/face 聚合语义与抽帧率无关，但门槛定标基于 1fps 抽帧，
	// 5fps 下分布可能略移——灰度前需用 pose-scan 重定标一次。
	FPS       int
	Threads   int // FFmpeg 解码、过滤、编码各自的线程上限，缺省为 1。
	VisMin    float64
	FaceMax   float64
	KeepRatio float64

	// 学习型门头段级投票（开封 #7 灰度）：enable 时段内头判舞窗占比 ≥ HeadFrac
	// 才保留段。本机开启复判时可单独补留，头加载失败时只放行原候选。
	HeadEnable    bool
	HeadModelPath string
	HeadFrac      float64
	MinDuration   int // 只用于复判从长段中保留连续的舞蹈子段。
	Links         *ClipLinks
}

// GatePassWith 参数化单秒判定（§22 定标：vis+face 两条件最优，ext 带无判别力已移除）。
func GatePassWith(f *FrameFeatures, o GateOptions) bool {
	if f == nil || !f.Detected {
		return true // 无姿态数据的秒不误杀
	}
	return f.VisRatio >= o.VisMin && f.FaceFrac <= o.FaceMax
}

var (
	lazyMu     sync.Mutex
	lazyDetect *gateDetector

	headMu      sync.Mutex
	headLoaded  *HeadModel
	headLoadedP string
)

// DefaultHeadModelPath 灰度头模型内置路径（配置 head_model 空时使用）。
const DefaultHeadModelPath = "D:/upload/_diag/train/gate_head/gate_head_v2_trees.json"

// lazyHead 懒加载学习型门头（按路径缓存；失败返回错误由调用方放行）。
func lazyHead(path string) (*HeadModel, error) {
	if path == "" {
		path = DefaultHeadModelPath
	}
	headMu.Lock()
	defer headMu.Unlock()
	if headLoaded != nil && headLoadedP == path {
		return headLoaded, nil
	}
	m, err := LoadHeadModel(path)
	if err != nil {
		return nil, err
	}
	headLoaded, headLoadedP = m, path
	return m, nil
}

// 切换模型时，最后一个使用旧会话的任务负责释放它。计数仅在 lazyMu 下访问。
type gateDetector struct {
	*Detector
	dll, model string
	users      int
}

func (d *gateDetector) release() {
	lazyMu.Lock()
	d.users--
	closeOld := d.users == 0 && lazyDetect != d
	lazyMu.Unlock()
	if closeOld {
		_ = d.Close()
	}
}

func lazyDetector(dllPath, modelPath string) (*gateDetector, error) {
	lazyMu.Lock()
	defer lazyMu.Unlock()
	if lazyDetect != nil && lazyDetect.dll == dllPath && lazyDetect.model == modelPath {
		lazyDetect.users++
		return lazyDetect, nil
	}
	d, err := NewDetector(dllPath, modelPath)
	if err != nil {
		return nil, err
	}
	if lazyDetect != nil && lazyDetect.users == 0 {
		_ = lazyDetect.Close()
	}
	lazyDetect = &gateDetector{Detector: d, dll: dllPath, model: modelPath, users: 1}
	return lazyDetect, nil
}

// FilterSegments 对候选段逐段抽帧（默认 5fps）跑姿态门：
// 段内「已知秒」通过占比 ≥ KeepRatio 才保留。无姿态数据的段放行（不误杀）。
// 抽帧/推理异常的段视为不可判定 → 放行（宁可多留，不误杀）。
//
// ctx 用于给本阶段单独预算：门是 CPU 密集段，若与 probe/cut 共用一条总超时，
// 慢门会把后面裁切饿死（线上出现过 60 分钟用尽、第一段 cut 直接 deadline exceeded）。
// 取消/超时时未判定的段一律放行（与「不可判定即放行」同一口径），并回传错误供调用方记日志。
func FilterSegments(ctx context.Context, ffmpegBin, src string, segs [][2]int, o GateOptions,
	dllPath, modelPath string) (kept [][2]int, dropped int, err error) {
	if ctx == nil {
		ctx = context.Background()
	}
	if err := ctx.Err(); err != nil {
		return segs, 0, err
	}
	if dllPath == "" {
		dllPath = "onnxruntime.dll"
	}
	if modelPath == "" {
		modelPath = "yolov8n-pose.onnx"
	}
	if o.FPS <= 0 {
		o.FPS = 5
	}
	det, err := lazyDetector(dllPath, modelPath)
	if err != nil {
		return segs, 0, fmt.Errorf("pose: 姿态门初始化失败（放行全部段）: %w", err)
	}
	defer det.release()
	budget := 0
	edges := make(map[[2]int][2]float64)
	var model *HeadModel
	var blocked [][2]int
	var focused bool
	if o.HeadEnable && SecondaryEnabled() {
		budget = 4 // 每个原片至多额外检查 4 窗，多路录制时限制推理开销。
		focused = focusSource(src, focusProfiles())
	}
	kept = [][2]int{}
	// abort 在段间与逐帧推理中检查：及时交回控制权，别把阶段预算耗在已判定不上的段上。
	abort := func(done int) ([][2]int, int, error) {
		return append(kept, segs[done:]...), dropped,
			fmt.Errorf("pose: 姿态门未完成（已判 %d/%d 段，未判段放行）: %w", done, len(segs), ctx.Err())
	}
	for i, sg := range segs {
		if ctx.Err() != nil {
			return abort(i)
		}
		st, en := sg[0], sg[1]
		dur := en - st
		if dur <= 0 {
			continue
		}
		cmd := gateFrameCommand(ctx, ffmpegBin, src, st, dur, o)
		ffs, frameErr := streamGateFrames(ctx, cmd, func(img image.Image) (*FramePose, error) {
			return det.detectImage(ctx, img)
		})
		if ctx.Err() != nil {
			return abort(i)
		}
		// 抽帧失败、流截断或推理失败时整段放行，不能用残缺片段算检出率。
		if frameErr != nil {
			log.Printf("[POSE-GATE] 段[%d-%ds] %v（整段放行）", st, en, frameErr)
			kept = append(kept, sg)
			continue
		}
		if len(ffs) == 0 {
			kept = append(kept, sg)
			continue
		}
		detCnt := 0
		for _, ff := range ffs {
			if ff.Detected {
				detCnt++
			}
		}
		// detmin 分母必须是帧数 len(ffs) 而不是秒数 dur：抽帧是 o.FPS fps，
		// detCnt 数的是帧——用 dur 当分母会把检出率放大 FPS 倍（5fps 下
		// detmin 0.2 实际只挡 4% 检出秒）。帧占比与抽帧率无关，
		// 等价于 §22 定标时 1fps 的「检出秒占比」语义。
		if float64(detCnt)/float64(len(ffs)) < o.DetMin {
			blocked = append(blocked, sg)
			// 现场砍留归因必需：门只记数量时无法区分「内容确实无人」与「运行时异常」
			log.Printf("[POSE-GATE] %s 段[%d-%ds] det关拒: 帧%d 检出%d det率=%.3f (<%.2f)",
				filepath.Base(src), st, en, len(ffs), detCnt, float64(detCnt)/float64(len(ffs)), o.DetMin)
			dropped++ // 姿态层几乎无证据 → 无人/特效/特写聊天场 → 拒
			continue
		}
		// 时序平滑（窗 3，仅在检出帧上取均值）
		smV, smF := make([]float64, len(ffs)), make([]float64, len(ffs))
		for i := range ffs {
			lo, hi := i-1, i+2
			if lo < 0 {
				lo = 0
			}
			if hi > len(ffs) {
				hi = len(ffs)
			}
			sv, sf, cnt := 0.0, 0.0, 0
			for k := lo; k < hi; k++ {
				if ffs[k].Detected {
					sv += ffs[k].VisRatio
					sf += ffs[k].FaceFrac
					cnt++
				}
			}
			if cnt == 0 {
				smV[i], smF[i] = ffs[i].VisRatio, ffs[i].FaceFrac
			} else {
				smV[i], smF[i] = sv/float64(cnt), sf/float64(cnt)
			}
		}
		known, okCnt := 0, 0
		sumV, sumF := 0.0, 0.0
		for i := range ffs {
			if !ffs[i].Detected {
				continue
			}
			known++
			sumV += smV[i]
			sumF += smF[i]
			if GatePassWith(&FrameFeatures{Detected: true, VisRatio: smV[i], FaceFrac: smF[i]}, o) {
				okCnt++
			}
		}
		if known == 0 {
			kept = append(kept, sg)
			continue
		}
		if float64(okCnt)/float64(known) >= o.KeepRatio {
			// 学习型门头段级投票（灰度）：段内滑 8s 窗（与训练口径一致，尾窗截短），
			// 头判舞窗占比 ≥ HeadFrac 才保留。头加载失败 → 放行（不误杀）。
			if o.HeadEnable {
				hm, herr := lazyHead(o.HeadModelPath)
				if herr != nil {
					log.Printf("[POSE-GATE] ⚠️ %s 头加载失败（放行）: %v", filepath.Base(src), herr)
					kept = append(kept, sg)
					continue
				}
				secs := headSeconds(ffs, o.FPS)
				model = hm
				votes := headVotes(secs, hm)
				ok, frac := votes.result(o.HeadFrac)
				if budget > 0 {
					check := func(windowCtx context.Context, start, duration int) (motionEvidence, bool) {
						return det.inspectWindow(windowCtx, ffmpegBin, src, start, duration, st, ffs, o)
					}
					if ok {
						reject, checked := tightenSegment(ctx, sg, votes, o.HeadFrac, budget, check)
						budget -= checked
						if !reject && budget > 0 {
							var n int
							reject, n = checkHighVotes(ctx, sg, votes, o.HeadFrac, budget, focused, check)
							budget -= n
						}
						if reject {
							log.Printf("[POSE-GATE] 复查排除静止段 [%d-%ds]", st, en)
							blocked = append(blocked, sg)
							dropped++
							continue
						}
						if len(secs) >= dur && dur >= 8 {
							edges[sg] = segmentAnchors(hm, secs[:dur], o)
						}
					} else {
						span, checked := reviewSegment(ctx, sg, votes, o, budget, check)
						budget -= checked
						if span[1] > span[0] {
							log.Printf("[POSE-GATE] 复判保留 [%d-%ds] → [%d-%ds]，检查 %d 窗", st, en, span[0], span[1], checked)
							sg, ok = span, true
						}
					}
					if ctx.Err() != nil {
						return abort(i)
					}
				}
				if !ok {
					log.Printf("[POSE-GATE] %s 段[%d-%ds] 头投票拒: 段内%d窗 frac_dance=%.3f (<%.2f)",
						filepath.Base(src), st, en, len(votes.probs), frac, o.HeadFrac)
					dropped++
					continue
				}
			}
			kept = append(kept, sg)
		} else {
			blocked = append(blocked, sg)
			log.Printf("[POSE-GATE] %s 段[%d-%ds] keep关拒: 检出帧%d 过%d keep率=%.3f (<%.2f) 平滑后均值 vis=%.3f face=%.3f",
				filepath.Base(src), st, en, known, okCnt, float64(okCnt)/float64(known), o.KeepRatio, sumV/float64(known), sumF/float64(known))
			dropped++
		}
	}
	if budget > 0 && o.Links != nil && (canReview(ctx) || len(segs) == 0) {
		if model == nil {
			var loadErr error
			model, loadErr = lazyHead(o.HeadModelPath)
			if loadErr != nil && len(segs) == 0 && o.Links.LoadScan != nil {
				return kept, dropped, loadErr
			}
		}
		if model != nil {
			kept, err = det.linkSegments(ctx, ffmpegBin, src, o, model, kept, blocked, edges, budget, len(segs) == 0)
			return kept, dropped, err
		}
	}
	return kept, dropped, nil
}

const gateFrameBoundary = "pose-frame"

func gateFrameCommand(ctx context.Context, bin, src string, start, duration int, o GateOptions) *exec.Cmd {
	threads := strconv.Itoa(max(1, o.Threads))
	// -ss 在 -i 前快速定位。解码和编码的线程参数分别作用于输入和输出。
	cmd := exec.CommandContext(ctx, bin, "-nostdin", "-v", "error", "-filter_threads", threads,
		"-ss", strconv.Itoa(start), "-t", strconv.Itoa(duration), "-threads", threads, "-i", src,
		"-vf", fmt.Sprintf("fps=%d,scale=480:-2", o.FPS), "-c:v", "mjpeg", "-q:v", "5",
		"-threads:v", threads, "-f", "mpjpeg", "-boundary_tag", gateFrameBoundary, "pipe:1")
	procutil.HideWindow(cmd)
	return cmd
}

// streamGateFrames 同步消费管道，只保留逐帧特征。进程退出失败时即使已读到部分帧，也整段放行。
// 错误会写到日志，仅返回阶段、帧序号和退出码，避免泄露路径、URL 或第三方错误中的敏感内容。
func streamGateFrames(ctx context.Context, cmd *exec.Cmd, detect func(image.Image) (*FramePose, error)) ([]*FrameFeatures, error) {
	out, err := cmd.StdoutPipe()
	if err != nil {
		return nil, fmt.Errorf("FFmpeg 输出管道创建失败")
	}
	if err := cmd.Start(); err != nil {
		return nil, fmt.Errorf("FFmpeg 启动失败")
	}
	ffs, readErr := readGateFrames(ctx, out, detect)
	if readErr != nil {
		// 提前停止消费时必须先终止生产者，否则 FFmpeg 可能阻塞在写满的管道上。
		_ = cmd.Process.Kill()
	}
	waitErr := cmd.Wait()
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if readErr != nil {
		return nil, readErr
	}
	if waitErr != nil {
		return nil, fmt.Errorf("FFmpeg 异常退出（退出码 %d）", cmd.ProcessState.ExitCode())
	}
	return ffs, nil
}

// FFmpeg 的 mpjpeg 在首帧前和每帧后输出一行边界。jpeg.Decode 会预读，
// 以 Content-Length 限制每次读取，避免吞掉下一帧。非空流只有边界后的 EOF 属于正常结束。
func readGateFrames(ctx context.Context, src io.Reader, detect func(image.Image) (*FramePose, error)) ([]*FrameFeatures, error) {
	r := bufio.NewReader(src)
	headers := textproto.NewReader(r)
	var ffs []*FrameFeatures
	for {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		line, err := r.ReadSlice('\n')
		if err == io.EOF && len(line) == 0 && len(ffs) == 0 {
			return nil, nil // 无输出时由 Wait 区分空片段和 FFmpeg 失败
		}
		if err != nil || string(line) != "--"+gateFrameBoundary+"\r\n" {
			return nil, fmt.Errorf("读取 %d 帧后 JPEG 帧边界缺失", len(ffs))
		}
		if _, err := r.Peek(1); err == io.EOF {
			return ffs, nil
		} else if err != nil {
			return nil, fmt.Errorf("读取 %d 帧后 FFmpeg 管道异常", len(ffs))
		}
		n := len(ffs) + 1
		header, err := headers.ReadMIMEHeader()
		if err != nil {
			return nil, fmt.Errorf("第 %d 帧 JPEG 头部读取失败", n)
		}
		size, err := strconv.ParseInt(header.Get("Content-Length"), 10, 64)
		if err != nil || size <= 0 {
			return nil, fmt.Errorf("第 %d 帧 JPEG 长度无效", n)
		}
		frame := &io.LimitedReader{R: r, N: size}
		img, err := jpeg.Decode(frame)
		if err != nil {
			return nil, fmt.Errorf("第 %d 帧 JPEG 解码失败", n)
		}
		line, err = r.ReadSlice('\n')
		if frame.N != 0 || err != nil || string(line) != "\r\n" {
			return nil, fmt.Errorf("第 %d 帧 JPEG 不完整", n)
		}
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		fp, err := detect(img)
		if err != nil {
			return nil, fmt.Errorf("第 %d 帧姿态推理失败", n)
		}
		ffs = append(ffs, FeaturesFromFrame(fp, img.Bounds().Dx(), img.Bounds().Dy()))
	}
}
