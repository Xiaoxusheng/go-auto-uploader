package web

import (
	"strings"
	"testing"
)

// 页面由 Go 直接嵌入。普通实例保留原有片池，导入和复核只在本机学习开启后出现。
func TestPoseLearningInEmbeddedConsole(t *testing.T) {
	_, page, found := strings.Cut(IndexHTML, `<section v-show="activeTab === 'pose_training'"`)
	if !found {
		t.Fatal("找不到姿态训练页")
	}
	panels, _, found := strings.Cut(page, `id="pose-sec-live"`)
	if !found {
		t.Fatal("原有实时过程卡丢失")
	}
	// 服务器可只开姿态门，不开本机学习。复判统计应只渲染一次，且不依赖学习开关。
	beforeLearning, learning, found := strings.Cut(panels, `<section v-if="learning.enabled"`)
	if !found {
		t.Fatal("缺少本机增量训练卡")
	}
	_, secondary, found := strings.Cut(beforeLearning, `<section v-if="poseT.summary.secondary"`)
	if !found || strings.Count(page, "高光复判已启用") != 1 {
		t.Fatal("高光复判应在本机训练卡外独立展示一次")
	}
	secondary, _, found = strings.Cut(secondary, "</section>")
	if !found || strings.Contains(secondary, "learning.enabled") {
		t.Fatal("复判卡不应依赖本机学习开关")
	}
	for _, marker := range []string{
		`aria-label="选择训练视频"`, `aria-label="视频导入进度"`,
		`'&idx=' + (learnItem.sec+n-1)`, `@click="saveLearnReview"`, `:disabled="!canSaveLearn"`,
		`learning.parity_passed`, `learning.baseline`, `未替换现用模型`,
		`aria-label="模型训练进度"`, `learning.auto_dance`, `learning.worker_state`,
	} {
		if !strings.Contains(learning, marker) {
			t.Errorf("训练面板缺少 %s", marker)
		}
	}
	for _, marker := range []string{
		`poseT.summary.secondary.checked`, `poseT.summary.secondary.kept`,
		`poseT.summary.secondary.elapsed_ms`, `poseT.summary.secondary.fallback`,
		`v-if="poseT.summary.secondary.joint_enabled"`, `肩胯和膝盖复判已启用`,
		`secondary.joint_checked`, `secondary.joint_unclear`, `secondary.joint_filtered`,
		`v-if="poseT.summary.secondary?.scan_clips != null"`, `全片轻量扫描`, `持续舞蹈`, `初筛补救`,
		`{{ poseT.summary.secondary.scan_clips }} 片`, `{{ poseT.summary.secondary.scan_cached }} 片`,
		`{{ poseT.summary.secondary.scan_added }} 段`, `{{ poseT.summary.secondary.scan_rescued }} 片`,
		`{{ poseT.summary.secondary.scan_skipped }} 片`,
		`动态阈值`, `跨片段关联`, `secondary.raised`, `secondary.lowered`, `secondary.rejected`,
		`secondary.bridges`, `secondary.boundaries`, `secondary.linked`,
		`v-if="poseT.summary.secondary.focus_checked != null"`, `{{ poseT.summary.secondary.focus_checked }} 窗`,
		`v-if="poseT.summary.secondary.focus_rejected != null"`, `{{ poseT.summary.secondary.focus_rejected }} 段`,
		`v-if="poseT.summary.secondary.focus_profiles != null"`, `{{ poseT.summary.secondary.focus_profiles }} 份`,
	} {
		if !strings.Contains(secondary, marker) {
			t.Errorf("复判面板缺少 %s", marker)
		}
	}
	for _, marker := range []string{
		`api.get('/pose_training/learning'`, `api.post('/pose_training/learning'`,
		`new URL('/api/v1/pose_training/import', location.origin)`,
		`xhr.setRequestHeader('Authorization', 'Bearer ' + token)`, `xhr.setRequestHeader('X-Video-Type', type)`,
		`xhr.send(file)`, `xhr.onabort`, `watch(learnVisible`, `clearInterval(learnTimer)`,
	} {
		if !strings.Contains(IndexHTML, marker) {
			t.Errorf("本机学习交互缺少 %s", marker)
		}
	}
}
