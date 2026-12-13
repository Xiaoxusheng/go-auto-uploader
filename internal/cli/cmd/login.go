package cmd

import (
	"bufio"
	"errors"
	"fmt"
	"os"
	"strings"
	"time"

	"github.com/spf13/cobra"

	"upload/internal/cli/client"
	"upload/internal/cli/profile"
	"upload/internal/cli/theme"
)

// defaultServer 一个 Profile 都没有时的默认服务端地址（uploader 的 --web-port 默认值）。
const defaultServer = "http://127.0.0.1:8080"

// defaultUser 未指定账号时的默认账号。
const defaultUser = "admin"

func newLoginCmd() *cobra.Command {
	var (
		username string
		name     string
		fromFile string
	)
	cmd := &cobra.Command{
		Use:   "login [-s 服务端地址] [-u 账号]",
		Short: "登录并把令牌保存到 Profile",
		Long: "登录 uploader 服务端。令牌保存在本机 Profile（权限 0600），之后的命令免密执行。\n" +
			"本机不保存密码，密码按下面的顺序读取：\n" +
			"  --from-file <文件>   从文件读第一行（适合脚本，文件请设为仅本人可读）\n" +
			"  stdin 是管道          从标准输入读一行，例如 echo \"$PASS\" | ucli login -s <地址> -u admin\n" +
			"  交互终端              无回显输入\n" +
			"不指定 -s 时登录当前 Profile 的服务端；一个 Profile 都没有时默认 " + defaultServer + "。",
		Args: noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			ctx := cmd.Context()
			server := env.Server
			if server == "" {
				if env.Interactive {
					var err error
					if server, err = env.ReadLine("服务端地址", defaultServer); err != nil {
						return err
					}
				} else {
					server = defaultServer
				}
			}
			server, err := profile.NormalizeURL(server)
			if err != nil {
				return err
			}

			user := strings.TrimSpace(username)
			if user == "" && env.Interactive && flags.server == "" && env.Server == "" {
				// 首次登录的引导向导：顺带问一次账号。其余情况静默取默认值，免得脚本被卡住。
				if user, err = env.ReadLine("账号", defaultUser); err != nil {
					return err
				}
			}
			if user == "" {
				user = defaultUser
			}

			password, err := readPassword(fromFile)
			if err != nil {
				return err
			}
			c := newClient(server)
			token, expiry, err := c.Login(ctx, user, password)
			password = ""
			if err != nil {
				return err
			}

			saved, switched, err := saveLogin(server, name, token, expiry)
			if err != nil {
				return fmt.Errorf("登录成功但保存令牌失败: %w", err)
			}
			msg := fmt.Sprintf("已登录 %s（Profile: %s）", server, saved)
			if switched {
				msg += "，已设为当前 Profile"
			} else if env.ProfileName != saved {
				msg += fmt.Sprintf("；当前 Profile 仍是 %s，执行 ucli profile use %s 可切换", env.ProfileName, saved)
			}
			env.Out.Done(msg, loginResult(saved, server, expiry))
			return nil
		},
	}
	cmd.Flags().StringVarP(&username, "user", "u", "", "登录账号（默认 "+defaultUser+"）")
	cmd.Flags().StringVar(&name, "name", "", "保存为指定名称的 Profile（默认按主机名生成）")
	cmd.Flags().StringVar(&fromFile, "from-file", "", "从文件读取密码（取第一行）")
	return cmd
}

// readPassword 按来源读取密码：--from-file 指定的文件，或 ReadSecret（终端无回显 / 管道读一行）。
func readPassword(fromFile string) (string, error) {
	if fromFile == "" {
		pwd, err := env.ReadSecret("密码")
		if err != nil {
			return "", err
		}
		if pwd == "" && env.Interactive {
			return "", errors.New("密码不能为空")
		}
		return pwd, nil
	}
	f, err := os.Open(fromFile)
	if err != nil {
		return "", fmt.Errorf("打开密码文件失败: %w", err)
	}
	defer f.Close()
	line, err := bufio.NewReader(f).ReadString('\n')
	if err != nil && line == "" {
		return "", fmt.Errorf("密码文件 %q 是空的", fromFile)
	}
	// Windows 记事本保存的文件常带 UTF-8 BOM，不去掉会悄悄混进密码导致校验失败。
	return strings.TrimRight(strings.TrimPrefix(line, "\ufeff"), "\r\n"), nil
}

// saveLogin 登记服务端并保存令牌，返回 Profile 名以及它是否因此成为当前 Profile。
//
// 只在「此前没有当前 Profile」时才切换当前 Profile：登录只负责凭据，
// 切换服务器必须由 ucli profile use 显式完成，避免下一条命令悄悄打到另一台机器上。
func saveLogin(server, name, token string, expiry int64) (saved string, switched bool, err error) {
	if name == "" {
		if name = env.Store.NameOfURL(server); name == "" {
			name = profile.DefaultName(server)
		}
	}
	_, _, err = env.Store.Current()
	hadCurrent := err == nil
	if _, err = env.Store.Add(name, server); err != nil {
		return "", false, err
	}
	if err = env.Store.SetToken(name, token, expiry); err != nil {
		return "", false, err
	}
	return name, !hadCurrent, nil
}

// loginResult 登录命令的机器可读结果。
// 令牌只落盘、不输出：stdout 常被重定向进日志。
func loginResult(name, server string, expiry int64) map[string]any {
	return map[string]any{
		"profile":      name,
		"server":       server,
		"token_expiry": formatExpiry(expiry),
	}
}

// formatExpiry 把令牌过期时刻格式化成本地时间；0 表示服务端没给。
func formatExpiry(expiry int64) string {
	if expiry <= 0 {
		return ""
	}
	return time.UnixMilli(expiry).Format(time.DateTime)
}

func newLogoutCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "logout",
		Short: "退出登录：吊销服务端令牌并清除本机凭据",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if env.Server == "" || env.Prof.Token == "" {
				env.Out.Info("当前未登录")
				return nil
			}
			c, err := env.Client()
			if err != nil {
				return err
			}
			revokeErr := c.Logout(cmd.Context())
			// 无论吊销是否成功，本机令牌都要清掉：用户要的是「这台机器不再处于登录状态」。
			if err := env.Store.ClearToken(env.ProfileName); err != nil {
				return fmt.Errorf("清除本机令牌失败: %w", err)
			}
			switch {
			case revokeErr == nil:
				env.Out.Done("已退出登录，令牌已在服务端吊销", map[string]any{"profile": env.ProfileName})
				return nil
			case client.IsUnauthenticated(revokeErr):
				// 令牌早就失效了，结果一样。
				env.Out.Done("已退出登录（服务端令牌此前已失效），本机凭据已清除",
					map[string]any{"profile": env.ProfileName})
				return nil
			}
			env.Out.Warn("本机凭据已清除，但服务端吊销令牌失败——该令牌在过期前仍然有效")
			return revokeErr
		},
	}
}

func newWhoamiCmd() *cobra.Command {
	return &cobra.Command{
		Use:   "whoami",
		Short: "查看当前 Profile 与登录状态",
		Args:  noArgs,
		RunE: func(cmd *cobra.Command, args []string) error {
			if env.Server == "" {
				// 两个输出都发：JSON 模式下提示走 stderr、结果走 stdout；表格模式下 JSON 那行被丢弃。
				env.Out.Info(profile.ErrNoProfile.Error())
				return env.Out.JSONLine(map[string]any{"profile": "", "server": "", "logged_in": false})
			}
			c, err := env.Client()
			if err != nil {
				return err
			}
			th := env.Out.Theme()
			ic := th.Icons()

			// 实际发一次请求：确认服务端可达、令牌仍被接受，顺带得到加密开关与往返时延。
			start := time.Now()
			_, err = c.Status(cmd.Context())
			latency := time.Since(start)

			res := map[string]any{
				"profile":      env.ProfileName,
				"server":       env.Server,
				"logged_in":    err == nil,
				"token_expiry": formatExpiry(env.Prof.Expiry),
				"latency_ms":   latency.Milliseconds(),
			}
			rows := [][2]string{
				{"Profile", th.PaintBold(th.Primary(), env.ProfileLabel())},
				{"服务端", env.Server},
			}
			if err != nil {
				res["error"] = err.Error()
				rows = append(rows, [2]string{"登录状态", th.PaintBold(th.Danger(), ic.Error+" 未登录或令牌已失效")})
			} else {
				res["encrypted"] = c.Encrypted()
				rows = append(rows,
					[2]string{"登录状态", th.PaintBold(th.Success(), ic.OK+" 已登录") +
						th.Paint(th.Muted(), "  令牌有效期至 "+formatExpiry(env.Prof.Expiry))},
					[2]string{"连接", th.PaintBold(th.Success(), ic.OK+" 可达") +
						th.Paint(th.Muted(), fmt.Sprintf(" · 延迟 %dms · 加密通道 %s",
							latency.Milliseconds(), onOff(c.Encrypted())))},
				)
			}
			// 登录状态不可用时也先把结果输出完再返回错误：视图给人看原因，退出码给脚本判断。
			if outErr := env.Out.Emit(res, func(theme.Theme, int) string { return th.KV(rows, 2) }); outErr != nil {
				return outErr
			}
			return err
		},
	}
}

// onOff 把布尔值写成「已启用 / 未启用」。
func onOff(b bool) string {
	if b {
		return "已启用"
	}
	return "未启用"
}
