package cmd

import (
	"context"
	"fmt"
	"slices"
	"strings"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/forms"
	"upload/internal/cli/theme"
)

// taskFlagsResult live flags 的 --json 结果。
type taskFlagsResult struct {
	OK     bool   `json:"ok"`
	Target string `json:"target"`
	// Changed 本次实际改动的项；只查看时为空数组。
	Changed []forms.ChangeJSON `json:"changed"`
	// Rejected 提交了但服务端没有接受的字段名。
	Rejected []string `json:"rejected"`
	// Reopens 改动里是否有需要重开录制会话的项。
	Reopens bool            `json:"reopens"`
	Flags   forms.TaskFlags `json:"flags"`
}

func newLiveFlagsCmd() *cobra.Command {
	var (
		record, screenshot bool
		// values 非布尔项的命令行原文；布尔项用 BoolVar，这样 --record 可以不带值。
		values map[string]*string
		show   bool
	)
	cmd := &cobra.Command{
		Use:   "flags [target] [--参数 值]...",
		Short: "查看或修改单个主播的 12 项参数（不传主播名交互选择）",
		Long: "查看或修改单个主播的参数。不写主播名时交互终端自动弹出模糊搜索列表。\n" +
			"不带任何 --参数 时：交互终端里弹出表单，否则打印当前值。\n" +
			"  ucli flags                                    # 模糊选主播 → 行内编辑 12 项参数\n" +
			"  ucli flags 旺仔 --quality uhd --segment-time 60\n" +
			"  ucli flags 旺仔 --window 20:00-02:00 --highlight on\n" +
			"  ucli flags 旺仔 --record=false                 # 布尔项关掉要写 =false\n" +
			"没写的项保持不变。三态项（水印 / 高光 / 只传高光 / 弹幕）取 follow / on / off。\n" +
			"带「重开会话」说明的项，在主播录制中修改时会先确认：当前分片在此收尾，随后无缝续录。",
		Args: func(cmd *cobra.Command, args []string) error {
			if len(args) == 0 && isInteractiveTTY() {
				return nil
			}
			return exactArgs(1, "<target>")(cmd, args)
		},
		ValidArgsFunction: completeFlagsArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			c, err := env.Client()
			if err != nil {
				return err
			}
			ctx := cmd.Context()
			var task client.BuiltinTask
			if len(args) == 0 {
				task, err = env.PickTarget(ctx, c, "选择要查看/修改参数的主播")
			} else {
				task, err = env.ResolveTarget(ctx, c, args[0])
			}
			if err != nil {
				return err
			}
			cur, err := forms.TaskFlagsFrom(task).Normalize()
			if err != nil {
				return fmt.Errorf("主播 %s 当前的参数无法识别: %w", targetLabel(task), err)
			}

			want, edited, err := flagEdits(cmd, cur, values, record, screenshot)
			if err != nil {
				return err
			}
			// 一项都没写：交互终端里用表单改，其余情况只展示。
			if len(edited) == 0 && !show && env.Interactive && !env.Out.JSON() {
				editor := forms.NewTaskFlagsEditor(cur, env.Out.Theme().HuhTheme(), env.Out.Width())
				if err := runForm(editor.Form); err != nil {
					return err
				}
				if want, err = editor.Apply(); err != nil {
					return err
				}
			}

			changes := forms.Changes(cur, want)
			if len(changes) == 0 {
				res := taskFlagsResult{OK: true, Target: task.Key(), Changed: []forms.ChangeJSON{}, Rejected: []string{}, Flags: cur}
				if err := env.Out.JSONLine(res); err != nil {
					return err
				}
				env.Out.Table(taskFlagsTable(cur, nil, env.Out.Theme()), "")
				if len(edited) > 0 {
					env.Out.Info("要改的项已经是目标值，未做修改")
				}
				return nil
			}

			// 录制中改「重开会话」类的参数会打断当前录制，先问一句。
			reopens := forms.Reopens(changes)
			if len(reopens) > 0 && theme.ClassOf(task.Status) == theme.ClassLive {
				prompt := fmt.Sprintf("%s 正在录制，修改「%s」会立即重开录制会话：当前分片在此处收尾，随后无缝续录。继续？",
					targetLabel(task), strings.Join(reopens, "、"))
				if err := env.MustConfirm(prompt); err != nil {
					return err
				}
			}

			ctl, _ := forms.Control(task.Platform, task.RoomID, cur, want)
			if err := c.BuiltinControl(ctx, ctl); err != nil {
				return err
			}
			// 服务端对不合法的取值是静默忽略的，回执里看不出来：重新拉一次任务，核对实际生效值。
			after, err := refetchFlags(ctx, c, task.Key())
			if err != nil {
				return err
			}
			var rejected []string
			for _, ch := range changes {
				i := forms.TaskFieldIndex(ch.Key)
				if want.Get(i) != after.Get(i) {
					rejected = append(rejected, ch.Key)
				}
			}

			th := env.Out.Theme()
			changed := make([]forms.ChangeJSON, len(changes))
			for i, ch := range changes {
				changed[i] = ch.JSON()
			}
			res := taskFlagsResult{OK: len(rejected) == 0, Target: task.Key(), Changed: changed,
				Rejected: rejected, Reopens: len(reopens) > 0, Flags: after}
			if err := env.Out.JSONLine(res); err != nil {
				return err
			}
			changedKeys := map[string]bool{}
			for _, ch := range changes {
				changedKeys[ch.Key] = true
			}
			if !env.Out.JSON() {
				label := targetLabel(task)
				for _, ch := range changes {
					if slices.Contains(rejected, ch.Key) {
						env.Out.Fail(fmt.Sprintf("%s：%s → %s 未被服务端接受（当前仍为 %s）", ch.Label, ch.From, ch.To, ch.From))
						continue
					}
					note := "热生效"
					if ch.Reopen {
						note = "重开会话"
					}
					env.Out.Println(changedLine(ch, note, th))
				}
				switch {
				case len(rejected) == len(changes):
					// 一项都没生效：上面已经逐项报过，这里不再报「已更新」。
				case len(rejected) > 0:
					env.Out.Warn(fmt.Sprintf("%s 的参数只生效了一部分：%d 项成功，%d 项被服务端忽略", label, len(changes)-len(rejected), len(rejected)))
				default:
					env.Out.OK(fmt.Sprintf("已更新 %s 的 %d 项参数", label, len(changes)))
				}
				env.Out.Table(taskFlagsTable(after, changedKeys, th), "")
				switch {
				case len(reopens) > 0 && theme.ClassOf(task.Status) == theme.ClassLive:
					env.Out.Info("已重开该主播的录制会话")
				case len(reopens) > 0:
					env.Out.Info("需要重开会话的项从下次开播起生效，其余已热生效")
				}
				if !after.Record && !after.Screenshot {
					env.Out.Warn("录制与截图都已关闭，该主播不会再产出任何文件")
				}
			}
			if len(rejected) > 0 {
				return fmt.Errorf("%d 项参数未被服务端接受", len(rejected))
			}
			return nil
		},
	}
	values = map[string]*string{}
	f := cmd.Flags()
	for _, field := range forms.TaskFields {
		switch field.Key {
		case "record":
			f.BoolVar(&record, field.Flag, false, field.Label+"：变化时重开会话")
		case "screenshot":
			f.BoolVar(&screenshot, field.Flag, false, field.Label+"：变化时重开会话")
		default:
			p := new(string)
			values[field.Key] = p
			f.StringVar(p, field.Flag, "", field.Label+"："+field.Hint)
		}
		registerTaskFlagCompletion(cmd, field.Flag)
	}
	f.BoolVar(&show, "show", false, "只打印当前值，不打开交互表单")
	return cmd
}

// changedLine 一项变更的回显：名称、旧值 → 新值、生效方式。
func changedLine(ch forms.Change, note string, th theme.Theme) string {
	label := theme.Pad(ch.Label, 14)
	return th.Paint(th.Muted(), th.Icons().Bullet+" "+label) + th.Paint(th.Muted(), ch.From) +
		" " + th.Paint(th.Muted(), th.Icons().Arrow) + " " + th.PaintBold(th.Primary(), ch.To) +
		th.Paint(th.Muted(), "   "+note)
}

// flagEdits 读出命令行上显式写过的项，套在 cur 上返回目标值与改了哪几项（按参数表顺序）。
func flagEdits(cmd *cobra.Command, cur forms.TaskFlags, values map[string]*string, record, screenshot bool) (forms.TaskFlags, []string, error) {
	want, edited := cur, []string(nil)
	for _, field := range forms.TaskFields {
		if !cmd.Flags().Changed(field.Flag) {
			continue
		}
		raw := ""
		switch field.Key {
		case "record":
			raw = fmt.Sprintf("%v", record)
		case "screenshot":
			raw = fmt.Sprintf("%v", screenshot)
		default:
			raw = *values[field.Key]
		}
		next, err := want.Set(field.Key, raw)
		if err != nil {
			return cur, nil, err
		}
		want, edited = next, append(edited, field.Key)
	}
	normalized, err := want.Normalize()
	if err != nil {
		return cur, nil, err
	}
	return normalized, edited, nil
}

// refetchFlags 重新拉取任务列表，取出指定主播当前生效的参数。
func refetchFlags(ctx context.Context, c *client.Client, key string) (forms.TaskFlags, error) {
	tasks, err := c.BuiltinTasks(ctx)
	if err != nil {
		return forms.TaskFlags{}, err
	}
	for _, t := range tasks {
		if t.Key() == key {
			return forms.TaskFlagsFrom(t).Normalize()
		}
	}
	return forms.TaskFlags{}, fmt.Errorf("主播 %s 已不在任务列表里", key)
}

// taskFlagsTable 12 项参数表。changed 里的项（刚改过的）值加亮、名称前带指针。
func taskFlagsTable(flags forms.TaskFlags, changed map[string]bool, th theme.Theme) theme.Table {
	tb := theme.Table{Columns: []theme.Column{{Title: "参数"}, {Title: "当前值"}, {Title: "生效方式"}}}
	for i, field := range forms.TaskFields {
		name := field.Label
		value := flags.Show(i)
		if changed[field.Key] {
			name = th.PaintBold(th.Primary(), th.Icons().Cursor) + " " + name
			value = th.PaintBold(th.Primary(), value)
		}
		tb.Rows = append(tb.Rows, []string{name, value, th.Paint(th.Muted(), field.Note)})
	}
	return tb
}

// completeFlagsArgs 第一个位置参数补主播，之后按方向键上下翻 flag 时补参数值。
func completeFlagsArgs(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
	if len(args) == 0 {
		return completeTargets(cmd, args, toComplete)
	}
	return nil, cobra.ShellCompDirectiveNoFileComp
}

// registerTaskFlagCompletion 给参数值补全：三态给 follow / on / off，画质给四个取值。
func registerTaskFlagCompletion(cmd *cobra.Command, name string) {
	var pairs [][2]string
	for _, field := range forms.TaskFields {
		if field.Flag != name {
			continue
		}
		switch field.Key {
		case "watermark", "highlight", "danmaku":
			pairs = [][2]string{{"follow", "跟随全局"}, {"on", "强制开"}, {"off", "强制关"}}
		case "highlight_only":
			pairs = [][2]string{{"follow", "跟随全局"}, {"on", "只传高光"}, {"off", "原片与高光都传"}}
		case "quality":
			pairs = [][2]string{{"follow", "跟随全局"}, {"uhd", "原画"}, {"hd", "高清"}, {"sd", "标清"}}
		case "record", "screenshot":
			pairs = [][2]string{{"true", "开"}, {"false", "关"}}
		}
	}
	if len(pairs) == 0 {
		return
	}
	_ = cmd.RegisterFlagCompletionFunc(name, func(cmd *cobra.Command, args []string, toComplete string) ([]string, cobra.ShellCompDirective) {
		return completions(pairs...)
	})
}
