package pose

import (
	"encoding/json"
	"math"
	"os"
	"path/filepath"
	"testing"
)

// golden 路径：仓库工作树内。缺失则跳过（其他机器/CI 无该产物）。
// 环境变量 HEAD_PARITY_GOLDEN / HEAD_PARITY_MODEL 可覆盖（验收新头版本用），默认生产 v2 产物。
const defaultGoldenPath = "D:/upload/_diag/train/gate_head/golden_parity.json"
const defaultHeadPath = "D:/upload/_diag/train/gate_head/gate_head_v2_trees.json"

func goldenPath() string {
	if v := os.Getenv("HEAD_PARITY_GOLDEN"); v != "" {
		return v
	}
	return defaultGoldenPath
}

func headPath() string {
	if v := os.Getenv("HEAD_PARITY_MODEL"); v != "" {
		return v
	}
	return defaultHeadPath
}

// TestHeadParitySklearn 头求值器与 sklearn 概率一致性：200 golden 样本须 1e-9 内一致。
func TestHeadParitySklearn(t *testing.T) {
	if _, err := os.Stat(goldenPath()); err != nil {
		t.Skip("golden 数据不存在，跳过")
	}
	m, err := LoadHeadModel(headPath())
	if err != nil {
		t.Fatalf("加载头失败: %v", err)
	}
	b, err := os.ReadFile(goldenPath())
	if err != nil {
		t.Fatal(err)
	}
	var golden struct {
		X  [][]float64 `json:"X"`
		P1 []float64   `json:"p1"`
	}
	if err := json.Unmarshal(b, &golden); err != nil {
		t.Fatal(err)
	}
	for i, x := range golden.X {
		p := m.HeadProb(x)
		if math.Abs(p-golden.P1[i]) > 1e-9 {
			t.Fatalf("样本 %d 概率不一致: go=%.12f sklearn=%.12f", i, p, golden.P1[i])
		}
	}
}

// TestHeadFeaturesShape 维度与 has_det 语义。
func TestHeadFeaturesShape(t *testing.T) {
	full := HeadFeatures([]FrameFeatures{
		{Detected: true, VisRatio: 0.8, FaceFrac: 0.05, ExtH: 0.5, Aspect: 0.6},
		{Detected: true, VisRatio: 0.9, FaceFrac: 0.06, ExtH: 0.6, Aspect: 0.7},
	})
	if len(full) != 18 {
		t.Fatalf("应 18 维，得 %d", len(full))
	}
	if full[0] != 1.0 || full[17] != 1.0 {
		t.Fatalf("全检出窗 det_rate/has_det 应为 1: %v %v", full[0], full[17])
	}
	if math.Abs(full[1]-0.85) > 1e-12 {
		t.Fatalf("vis_mean 应 0.85，得 %v", full[1])
	}
	empty := HeadFeatures([]FrameFeatures{{Detected: false}, {Detected: false}})
	if empty[0] != 0.0 || empty[17] != 0.0 || empty[1] != 0 {
		t.Fatalf("无检出窗口径错: %v", empty)
	}
}

// TestHeadSegmentVote 段级投票：强舞段保留、强非舞段否决、过短段保留。
func TestHeadSegmentVote(t *testing.T) {
	// 手工单叉树：feature0 > 0.5 → 舞（logodds +10），否则非舞（-10）
	m := &HeadModel{
		LearningRate: 1.0,
		InitLogodds:  0,
		Trees: []headTree{{
			Feature:       []int{1, 1, 1},
			Threshold:     []float64{0.5, 0, 0},
			ChildrenLeft:  []int{1, -1, -1},
			ChildrenRight: []int{2, -1, -1},
			LeafValue:     []float64{0, -10, 10},
		}},
	}
	mkSecs := func(f0 float64, n int) []FrameFeatures {
		secs := make([]FrameFeatures, 0, n)
		for i := 0; i < n; i++ {
			secs = append(secs, FrameFeatures{Detected: true, VisRatio: f0, FaceFrac: 0.1, ExtH: 0.5, Aspect: 0.6})
		}
		return secs
	}
	// 16 秒全高特征 → 两窗全判舞 → frac 1.0 ≥ 0.5 → 保留
	ok, frac := headSegmentVote(mkSecs(0.9, 16), m, 0.5)
	if !ok || math.Abs(frac-1.0) > 1e-9 {
		t.Fatalf("强舞段应保留 frac=1.0，得 ok=%v frac=%v", ok, frac)
	}
	// 16 秒全低特征 → 两窗全非舞 → frac 0 → 否决
	ok, frac = headSegmentVote(mkSecs(0.1, 16), m, 0.5)
	if ok || frac != 0 {
		t.Fatalf("强非舞段应否决，得 ok=%v frac=%v", ok, frac)
	}
	// 3 秒过短段（<8 窗仍成窗）→ 高特征保留
	ok, _ = headSegmentVote(mkSecs(0.9, 3), m, 0.5)
	if !ok {
		t.Fatal("过短强舞段应保留")
	}
	// 空段 → 保留（不误杀）
	if ok, _ := headSegmentVote(nil, m, 0.5); !ok {
		t.Fatal("空段应保留")
	}
}

// TestHeadSecondsBucketing 5fps 帧按秒取首帧。
func TestHeadSecondsBucketing(t *testing.T) {
	ffs := make([]*FrameFeatures, 12) // 2.4 秒 @5fps
	for i := range ffs {
		ffs[i] = &FrameFeatures{Detected: true, VisRatio: float64(i)}
	}
	secs := headSeconds(ffs, 5)
	if len(secs) != 3 {
		t.Fatalf("12 帧 @5fps 应 3 秒桶，得 %d", len(secs))
	}
	// 每桶首帧：秒 0 → 帧 0（vis 0），秒 1 → 帧 5（vis 5），秒 2 → 帧 10（vis 10）
	for i, want := range []float64{0, 5, 10} {
		if secs[i].VisRatio != want {
			t.Fatalf("桶 %d 首帧 vis 应 %v，得 %v", i, want, secs[i].VisRatio)
		}
	}
}

func TestHeadContext12(t *testing.T) {
	secs := make([]FrameFeatures, 20)
	for i := range secs {
		secs[i] = FrameFeatures{Detected: true, VisRatio: float64(i) * 0.01, FaceFrac: 0.08, ExtH: 0.4, Aspect: 0.5}
	}
	// 首窗无前邻
	c0 := HeadContext12(secs, 0)
	if len(c0) != 12 || c0[0] != 0 || c0[5] != 0 || c0[6] != 1 || c0[11] != 1 {
		t.Fatalf("首窗上下文异常: %v", c0)
	}
	// 中窗前后邻均有
	c8 := HeadContext12(secs, 8)
	if c8[0] != 1 || c8[5] != 1 || c8[6] != 1 || c8[11] != 1 {
		t.Fatalf("中窗上下文异常: %v", c8)
	}
	if math.Abs(c8[1]-0.035) > 1e-12 {
		t.Fatalf("前邻 vis_mean 应 0.035，得 %v", c8[1])
	}
	// 尾窗无后邻
	c16 := HeadContext12(secs, 16)
	if c16[5] != 1 || c16[6] != 0 || c16[11] != 0 {
		t.Fatalf("尾窗上下文异常: %v", c16)
	}
}

func TestHeadKpt12FeaturesScaleInvariant(t *testing.T) {
	mkFrame := func(scale, hipX, hipY, wriOffset float64) FrameFeatures {
		var k [17]Landmark
		set := func(i int, x, y, c float64) { k[i] = Landmark{X: x * scale, Y: y * scale, Conf: c} }
		set(kLSho, hipX-20, hipY-100, 0.9)
		set(kRSho, hipX+20, hipY-100, 0.9)
		set(kLElb, hipX-35, hipY-60, 0.9)
		set(kRElb, hipX+35, hipY-60, 0.9)
		set(kLWri, hipX-40-wriOffset, hipY-40, 0.9)
		set(kRWri, hipX+40+wriOffset, hipY-40, 0.9)
		set(kLHip, hipX-15, hipY, 0.9)
		set(kRHip, hipX+15, hipY, 0.9)
		set(kLKne, hipX-15, hipY+60, 0.8)
		set(kRKne, hipX+15, hipY+60, 0.8)
		set(kLAnk, hipX-15, hipY+120, 0.8)
		set(kRAnk, hipX+15, hipY+120, 0.8)
		return FrameFeatures{Detected: true, HasKpts: true, Kpts: k}
	}
	win1 := []FrameFeatures{
		mkFrame(1.0, 200, 400, 0),
		mkFrame(1.0, 220, 390, 30),
		mkFrame(1.0, 190, 410, 10),
		mkFrame(1.0, 230, 395, 45),
	}
	win2 := []FrameFeatures{
		mkFrame(2.5, 200, 400, 0),
		mkFrame(2.5, 220, 390, 30),
		mkFrame(2.5, 190, 410, 10),
		mkFrame(2.5, 230, 395, 45),
	}
	f1 := HeadKpt12Features(win1)
	f2 := HeadKpt12Features(win2)
	if len(f1) != 12 {
		t.Fatalf("应 12 维，得 %d", len(f1))
	}
	if f1[0] <= 0 || f1[5] <= 0 || f1[10] != 1.0 {
		t.Fatalf("动态特征应为正且 leg_vis=1: %v", f1)
	}
	for i := range f1 {
		if math.Abs(f1[i]-f2[i]) > 1e-6 {
			t.Fatalf("第 %d 维不满足尺度不变性: 1x=%.9f 2.5x=%.9f", i, f1[i], f2[i])
		}
	}
}

func TestHeadModelLayoutsAndValidation(t *testing.T) {
	dir := t.TempDir()
	write := func(name string, feats []string, featIdx int) string {
		p := filepath.Join(dir, name)
		m := HeadModel{
			Version:      "test",
			Features:     feats,
			LearningRate: 1,
			Trees: []headTree{{
				Feature:       []int{featIdx, 0, 0},
				Threshold:     []float64{0.5, 0, 0},
				ChildrenLeft:  []int{1, -1, -1},
				ChildrenRight: []int{2, -1, -1},
				LeafValue:     []float64{0, -5, 5},
			}},
		}
		b, err := json.Marshal(m)
		if err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(p, b, 0o600); err != nil {
			t.Fatal(err)
		}
		return p
	}
	all42 := append(append(append([]string(nil), head18Names...), headCtx12Names...), headKpt12Names...)
	cases := []struct {
		name  string
		feats []string
		want  int
	}{
		{"18d.json", head18Names, 18},
		{"ctx30.json", append(append([]string(nil), head18Names...), headCtx12Names...), 30},
		{"kpt12.json", headKpt12Names, 12},
		{"18k12.json", append(append([]string(nil), head18Names...), headKpt12Names...), 30},
		{"all42.json", all42, 42},
	}
	secs := make([]FrameFeatures, 16)
	for _, tc := range cases {
		m, err := LoadHeadModel(write(tc.name, tc.feats, tc.want-1))
		if err != nil {
			t.Fatalf("%s 加载失败: %v", tc.name, err)
		}
		if got := len(m.windowFeatures(secs, 0)); got != tc.want {
			t.Fatalf("%s 特征维度应 %d，得 %d", tc.name, tc.want, got)
		}
	}
	if m, err := LoadHeadModel(write("prefix1.json", []string{"det_rate"}, 0)); err != nil {
		t.Fatalf("18d 前缀兼容模型加载失败: %v", err)
	} else if got := len(m.windowFeatures(secs, 0)); got != 18 {
		t.Fatalf("prefix1 特征维度应 18，得 %d", got)
	}
	if _, err := LoadHeadModel(write("prefix1_oob.json", []string{"det_rate"}, 1)); err == nil {
		t.Fatal("prefix1 越界特征索引应报错")
	}
	if _, err := LoadHeadModel(write("bad_feat.json", []string{"unknown"}, 0)); err == nil {
		t.Fatal("未知特征布局应报错")
	}
	if _, err := LoadHeadModel(write("oob.json", headKpt12Names, 12)); err == nil {
		t.Fatal("越界特征索引应报错")
	}
}

// TestHeadKpt12PythonParity 校验 Go HeadKpt12Features 与 Python 训练端提取结果 1e-9 内逐维一致。
func TestHeadKpt12PythonParity(t *testing.T) {
	path := os.Getenv("HEAD_KPT12_PARITY")
	if path == "" {
		t.Skip("未设置 HEAD_KPT12_PARITY，跳过 17 点对账")
	}
	b, err := os.ReadFile(path)
	if err != nil {
		t.Skip("无 17 点对账夹具，跳过")
	}
	var samples []struct {
		Frames [][17][3]float64 `json:"frames"`
		Want   []float64        `json:"want"`
	}
	if err := json.Unmarshal(b, &samples); err != nil {
		t.Fatal(err)
	}
	for si, s := range samples {
		ffs := make([]FrameFeatures, len(s.Frames))
		for fi, fr := range s.Frames {
			var kpts [17]Landmark
			maxC := 0.0
			for k := 0; k < 17; k++ {
				kpts[k] = Landmark{X: fr[k][0], Y: fr[k][1], Conf: fr[k][2]}
				if fr[k][2] > maxC {
					maxC = fr[k][2]
				}
			}
			ffs[fi] = FrameFeatures{HasKpts: maxC > 0, Kpts: kpts}
		}
		got := HeadKpt12Features(ffs)
		if len(got) != len(s.Want) {
			t.Fatalf("样本 %d 维数不符: %d vs %d", si, len(got), len(s.Want))
		}
		for j := range got {
			if math.Abs(got[j]-s.Want[j]) > 1e-9 {
				t.Fatalf("样本 %d 第 %d 维 (%s) 不一致: go=%.12f py=%.12f", si, j, headKpt12Names[j], got[j], s.Want[j])
			}
		}
	}
}
