//go:build cgo

// ONNX 姿态推理（仅 cgo 构建可用）。见 pose.go 文档。
package pose

import (
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/jpeg" // jpeg 解码注册
	_ "image/png"
	"os"
	"runtime"
	"strconv"
	"sync"

	ort "github.com/yalue/onnxruntime_go"
)

// 运行时为进程全局状态，初始化期间不能并发切换库路径。
var initMu sync.Mutex

// Detector 绑定一组可复用的输入、输出。多个高光任务共享时一次只执行一帧。
type Detector struct {
	mu            sync.Mutex
	session       *ort.AdvancedSession
	input, output *ort.Tensor[float32]
}

func poseThreads() int {
	if n, err := strconv.Atoi(os.Getenv("UPLOADER_POSE_THREADS")); err == nil && n >= 1 && n <= 4 {
		return n
	}
	// 小主机给录制、抽帧和上传留出 CPU。较大的训练机也限制线程池大小。
	return min(4, max(1, runtime.GOMAXPROCS(0)/2))
}

// NewDetector 初始化运行时并加载固定输入为 640×640 的 yolov8n-pose。
func NewDetector(dllPath, modelPath string) (*Detector, error) {
	initMu.Lock()
	defer initMu.Unlock()
	if !ort.IsInitialized() {
		ort.SetSharedLibraryPath(dllPath)
		if err := ort.InitializeEnvironment(); err != nil {
			return nil, fmt.Errorf("pose: 初始化 ORT 环境: %w", err)
		}
	}
	opts, err := ort.NewSessionOptions()
	if err != nil {
		return nil, fmt.Errorf("pose: 创建会话配置: %w", err)
	}
	defer opts.Destroy()
	if err := opts.SetIntraOpNumThreads(poseThreads()); err != nil {
		return nil, fmt.Errorf("pose: 设置算子线程数: %w", err)
	}
	if err := opts.SetInterOpNumThreads(1); err != nil {
		return nil, fmt.Errorf("pose: 设置并行度: %w", err)
	}
	for _, key := range []string{"session.intra_op.allow_spinning", "session.inter_op.allow_spinning"} {
		if err := opts.AddSessionConfigEntry(key, "0"); err != nil {
			return nil, fmt.Errorf("pose: 设置 %s: %w", key, err)
		}
	}
	d := &Detector{}
	d.input, err = ort.NewEmptyTensor[float32](ort.NewShape(1, 3, InSize, InSize))
	if err != nil {
		return nil, fmt.Errorf("pose: 创建输入张量: %w", err)
	}
	d.output, err = ort.NewEmptyTensor[float32](ort.NewShape(1, poseRows, poseCells))
	if err != nil {
		_ = d.Close()
		return nil, fmt.Errorf("pose: 创建输出张量: %w", err)
	}
	d.session, err = ort.NewAdvancedSession(modelPath, []string{"images"}, []string{"output0"},
		[]ort.Value{d.input}, []ort.Value{d.output}, opts)
	if err != nil {
		_ = d.Close()
		return nil, fmt.Errorf("pose: 加载模型: %w", err)
	}
	return d, nil
}

// Close 等待正在执行的帧结束，先释放会话，再释放绑定的张量。
func (d *Detector) Close() error {
	d.mu.Lock()
	defer d.mu.Unlock()
	var err error
	if d.session != nil {
		err = d.session.Destroy()
		d.session = nil
	}
	if d.output != nil {
		err = errors.Join(err, d.output.Destroy())
		d.output = nil
	}
	if d.input != nil {
		err = errors.Join(err, d.input.Destroy())
		d.input = nil
	}
	return err
}

// DetectFile 对图片文件跑姿态推理。
func (d *Detector) DetectFile(path string) (*FramePose, error) {
	f, err := openImage(path)
	if err != nil {
		return nil, err
	}
	return d.DetectImage(f)
}
func openImage(path string) (image.Image, error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, err
	}
	defer f.Close()
	img, _, err := image.Decode(f)
	return img, err
}

// DetectImage 对单帧跑姿态推理（取置信度最高的人）。
func (d *Detector) DetectImage(img image.Image) (*FramePose, error) {
	return d.detectImage(context.Background(), img)
}

func (d *Detector) detectImage(ctx context.Context, img image.Image) (*FramePose, error) {
	if img == nil || img.Bounds().Empty() {
		return nil, errors.New("pose: 图像为空")
	}
	d.mu.Lock()
	defer d.mu.Unlock()
	// 等待其他分片推理期间可能已用完阶段预算，避免再跑一帧。
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if d.session == nil {
		return nil, errors.New("pose: 会话已关闭")
	}
	lb := fillPoseInput(d.input.GetData(), img)
	if err := d.session.Run(); err != nil {
		return nil, err
	}
	return decodeYOLOPose(d.output.GetData(), lb), nil
}
