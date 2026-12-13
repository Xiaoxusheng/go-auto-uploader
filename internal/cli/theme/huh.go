package theme

import (
	"charm.land/huh/v2"
	"charm.land/lipgloss/v2"
)

// HuhTheme 返回与 ucli 色板一致的 Huh 表单主题：品牌蓝聚焦、红报错、绿光标。
//
// 明暗以本主题为准，不采用 Huh 自己对终端背景的探测——表单要和同一屏里的
// 表格、卡片用同一套色，而不是各测各的。
func (t Theme) HuhTheme() huh.Theme {
	return huh.ThemeFunc(func(bool) *huh.Styles {
		s := huh.ThemeBase(t.Dark)
		ic := t.Icons()
		primary, danger, success := t.Primary(), t.Danger(), t.Success()
		buttonFg := t.adaptive("#FFFFFF", "#0B0B0C")
		buttonBg := t.adaptive("#F1F3F5", "#27272A")

		s.Focused.Base = s.Focused.Base.BorderForeground(primary)
		if t.ASCII {
			s.Focused.Base = s.Focused.Base.BorderStyle(lipgloss.ASCIIBorder())
		}
		s.Focused.Card = s.Focused.Base
		s.Focused.Title = s.Focused.Title.Foreground(primary).Bold(true)
		s.Focused.NoteTitle = s.Focused.NoteTitle.Foreground(primary).Bold(true).MarginBottom(1)
		s.Focused.Directory = s.Focused.Directory.Foreground(primary)
		s.Focused.Description = s.Focused.Description.Foreground(t.Muted())
		s.Focused.ErrorIndicator = s.Focused.ErrorIndicator.Foreground(danger)
		s.Focused.ErrorMessage = s.Focused.ErrorMessage.Foreground(danger)
		s.Focused.SelectSelector = s.Focused.SelectSelector.Foreground(primary)
		s.Focused.NextIndicator = s.Focused.NextIndicator.Foreground(primary).SetString(ic.Cursor + " ")
		s.Focused.PrevIndicator = s.Focused.PrevIndicator.Foreground(primary)
		s.Focused.Option = s.Focused.Option.Foreground(t.adaptive("#18181B", "#F4F4F5"))
		s.Focused.MultiSelectSelector = s.Focused.MultiSelectSelector.Foreground(primary)
		s.Focused.SelectedOption = s.Focused.SelectedOption.Foreground(success)
		s.Focused.SelectedPrefix = lipgloss.NewStyle().Foreground(success).SetString(ic.OK + " ")
		s.Focused.UnselectedPrefix = lipgloss.NewStyle().Foreground(t.Muted()).SetString(ic.Idle + " ")
		s.Focused.UnselectedOption = s.Focused.UnselectedOption.Foreground(t.adaptive("#18181B", "#F4F4F5"))
		s.Focused.FocusedButton = s.Focused.FocusedButton.Foreground(buttonFg).Background(primary)
		s.Focused.Next = s.Focused.FocusedButton
		s.Focused.BlurredButton = s.Focused.BlurredButton.Foreground(t.Muted()).Background(buttonBg)

		s.Focused.TextInput.Cursor = s.Focused.TextInput.Cursor.Foreground(success)
		s.Focused.TextInput.Placeholder = s.Focused.TextInput.Placeholder.Foreground(t.Muted())
		s.Focused.TextInput.Prompt = s.Focused.TextInput.Prompt.Foreground(primary)

		s.Blurred = s.Focused
		s.Blurred.Base = s.Focused.Base.BorderStyle(lipgloss.HiddenBorder())
		s.Blurred.Card = s.Blurred.Base
		s.Blurred.NextIndicator = lipgloss.NewStyle()
		s.Blurred.PrevIndicator = lipgloss.NewStyle()

		s.Group.Title = s.Focused.Title
		s.Group.Description = s.Focused.Description

		s.Help.Ellipsis = s.Help.Ellipsis.Foreground(t.Muted())
		s.Help.ShortKey = s.Help.ShortKey.Foreground(primary)
		s.Help.ShortDesc = s.Help.ShortDesc.Foreground(t.Muted())
		s.Help.ShortSeparator = s.Help.ShortSeparator.Foreground(t.Border())
		if t.ASCII {
			s.Help.ShortSeparator = s.Help.ShortSeparator.SetString(" - ")
			s.Help.FullSeparator = s.Help.FullSeparator.SetString("  ")
		}
		s.Help.FullKey = s.Help.FullKey.Foreground(primary)
		s.Help.FullDesc = s.Help.FullDesc.Foreground(t.Muted())
		s.Help.FullSeparator = s.Help.FullSeparator.Foreground(t.Border())
		return s
	})
}
