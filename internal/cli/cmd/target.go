package cmd

import (
	"context"
	"fmt"
	"sort"
	"strings"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/theme"
)

// 匹配分档。只有与最高分同档的结果才保留：精确命中之外不再混进「只是包含」的任务。
const (
	scoreKeyExact  = 100 // Platform_RoomID
	scoreNameExact = 80  // 主播名完全相等（忽略大小写）
	scoreRoomExact = 70  // 房间号完全相等
	scoreNamePart  = 40  // 主播名包含关键词
	scoreRoomPart  = 30  // 房间号包含关键词
)

// matchScore 给单个任务打匹配分；0 表示不匹配。target 为空时匹配全部（供补全使用）。
func matchScore(t client.BuiltinTask, target string) int {
	if target == "" {
		return 1
	}
	room := strings.TrimSpace(t.RoomID)
	name := strings.TrimSpace(t.AnchorName)
	switch {
	case strings.EqualFold(t.Key(), target):
		return scoreKeyExact
	case room != "" && room == target:
		return scoreRoomExact
	case name != "" && strings.EqualFold(name, target):
		return scoreNameExact
	}
	// 以下为模糊匹配：纯数字关键词同时按「房间号前缀」理解，其余只看主播名。
	if name != "" && strings.Contains(strings.ToLower(name), strings.ToLower(target)) {
		return scoreNamePart
	}
	if room != "" && len([]rune(target)) >= 2 && strings.Contains(strings.ToLower(room), strings.ToLower(target)) {
		return scoreRoomPart
	}
	return 0
}

// FindTargets 在任务列表里查找 target。
//
// target 可以是主播名（支持部分匹配，如「旺仔」）、房间号，或完整键 Platform_RoomID。
// 结果按匹配度从高到低排序，同分按 Platform_RoomID 排序，保证每次输出顺序一致。
func FindTargets(tasks []client.BuiltinTask, target string) []client.BuiltinTask {
	target = strings.TrimSpace(target)
	type hit struct {
		task  client.BuiltinTask
		score int
	}
	var hits []hit
	top := 0
	for _, t := range tasks {
		s := matchScore(t, target)
		if s == 0 {
			continue
		}
		if s > top {
			top = s
		}
		hits = append(hits, hit{t, s})
	}
	sort.SliceStable(hits, func(i, j int) bool {
		if hits[i].score != hits[j].score {
			return hits[i].score > hits[j].score
		}
		return hits[i].task.Key() < hits[j].task.Key()
	})
	out := make([]client.BuiltinTask, 0, len(hits))
	for _, h := range hits {
		if h.score == top {
			out = append(out, h.task)
		}
	}
	return out
}

// targetLabel 任务的「主播名 (平台 / 房间号)」展示；没有主播名时只显示平台与房间号。
func targetLabel(t client.BuiltinTask) string {
	if name := strings.TrimSpace(t.AnchorName); name != "" {
		return fmt.Sprintf("%s (%s / %s)", name, t.Platform, t.RoomID)
	}
	return fmt.Sprintf("%s / %s", t.Platform, t.RoomID)
}

// ResolveTarget 把用户输入的 target 解析成唯一的直播任务。
//
// 命中唯一任务直接返回；命中多个时在交互终端里弹出选择列表，
// 非交互环境则报错并列出全部候选，提示把关键词写得更具体。
func (e *Env) ResolveTarget(ctx context.Context, c *client.Client, target string) (client.BuiltinTask, error) {
	tasks, err := c.BuiltinTasks(ctx)
	if err != nil {
		return client.BuiltinTask{}, err
	}
	matches := FindTargets(tasks, target)
	switch len(matches) {
	case 1:
		return matches[0], nil
	case 0:
		return client.BuiltinTask{}, fmt.Errorf("没有匹配 %q 的直播任务（可先执行 ucli live ls 查看任务列表）", target)
	}
	items := make([]string, len(matches))
	for i, t := range matches {
		items[i] = fmt.Sprintf("%s  ·  %s", targetLabel(t), t.Status)
	}
	i, err := e.Select(fmt.Sprintf("%q 匹配到 %d 个主播，请选择", target, len(matches)), items)
	if err != nil {
		return client.BuiltinTask{}, err
	}
	return matches[i], nil
}

// PickTarget 未传入 <target> 时在交互终端内弹出带模糊过滤的主播选择列表。
// 优先把「录制中 / 异常 / 过渡」排在最前，方便一眼选中最需要处理的主播。
func (e *Env) PickTarget(ctx context.Context, c *client.Client, title string) (client.BuiltinTask, error) {
	if !e.Interactive {
		return client.BuiltinTask{}, fmt.Errorf("至少需要 1 个参数（<target>），可指定主播名、房间号或 平台_房间号")
	}
	tasks, err := c.BuiltinTasks(ctx)
	if err != nil {
		return client.BuiltinTask{}, err
	}
	if len(tasks) == 0 {
		return client.BuiltinTask{}, fmt.Errorf("当前没有任何直播任务（可先执行 ucli add 添加）")
	}
	ordered := append([]client.BuiltinTask(nil), tasks...)
	prio := func(status string) int {
		switch theme.ClassOf(status) {
		case theme.ClassLive:
			return 0
		case theme.ClassError:
			return 1
		case theme.ClassTransient:
			return 2
		case theme.ClassIdle:
			return 3
		case theme.ClassSkipped:
			return 4
		case theme.ClassPaused:
			return 5
		}
		return 6
	}
	sort.SliceStable(ordered, func(i, j int) bool {
		pi, pj := prio(ordered[i].Status), prio(ordered[j].Status)
		if pi != pj {
			return pi < pj
		}
		return ordered[i].Key() < ordered[j].Key()
	})
	items := make([]string, len(ordered))
	for i, t := range ordered {
		name := strings.TrimSpace(theme.StripEmoji(t.AnchorName))
		if name == "" {
			name = t.RoomID
		}
		items[i] = fmt.Sprintf("[%s] %s  ·  %s  (%s)", platformLabel(t.Platform), name, t.Status, t.RoomID)
	}
	idx, err := e.Select(title, items)
	if err != nil {
		return client.BuiltinTask{}, err
	}
	return ordered[idx], nil
}

// completeTargets 给 <target> 参数提供动态补全。
//
// 补全值一律用 Platform_RoomID（唯一，不会在执行时再产生歧义），
// 说明栏给出主播名与房间号；按已输入的前缀做同样的模糊匹配。
func completeTargets(cmd *cobra.Command, _ []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	c, err := env.Client()
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	tasks, err := c.BuiltinTasks(cmd.Context())
	if err != nil {
		return nil, cobra.ShellCompDirectiveNoFileComp
	}
	matches := FindTargets(tasks, toComplete)
	out := make([]string, 0, len(matches))
	for _, t := range matches {
		label := t.AnchorName
		if label == "" || strings.EqualFold(label, t.RoomID) {
			label = t.Platform
		}
		out = append(out, fmt.Sprintf("%s\t%s %s %s", t.Key(), label, t.RoomID, t.Status))
	}
	return out, cobra.ShellCompDirectiveNoFileComp
}

// matchPlatform 判断任务平台是否匹配用户输入的筛选值。
// 大小写不敏感、按前缀匹配，中英文都认：douyin / dy / 抖音 / d 均可匹配 Douyin。
func matchPlatform(platform, filter string) bool {
	filter = strings.ToLower(strings.TrimSpace(filter))
	if filter == "" {
		return true
	}
	if strings.HasPrefix(strings.ToLower(platform), filter) {
		return true
	}
	for _, alias := range platformAliases[platform] {
		if strings.HasPrefix(alias, filter) {
			return true
		}
	}
	return false
}

// platformAliases 各平台的中文与常见简称（小写），补足英文名之外的叫法。
var platformAliases = map[string][]string{
	"Douyin":   {"抖音", "dy"},
	"Bilibili": {"哔哩哔哩", "b站", "bili"},
	"Kuaishou": {"快手", "ks"},
	"Soop":     {"sooplive"},
}

// platformLabel 平台的中文短名，用于表格里的平台徽章。
func platformLabel(platform string) string {
	switch platform {
	case "Douyin":
		return "抖音"
	case "Bilibili":
		return "B站"
	case "Kuaishou":
		return "快手"
	case "Soop":
		return "SOOP"
	}
	return platform
}
