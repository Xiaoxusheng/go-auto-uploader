package recorder

import (
	"errors"
	"fmt"
	"log"
	"os"
	"strings"

	"upload/internal/fsutil"
)

// writeBuiltinURLsFile 原子写回 builtin_urls.txt，避免非原子覆写中途被 3 秒热重载
// 读到截断内容而将未写完的主播误判为“已删除”并强行停录。
func writeBuiltinURLsFile(data []byte) error {
	if err := fsutil.AtomicWrite("builtin_urls.txt", data, 0644); err != nil {
		log.Printf("[BUILTIN] ⚠️ 原子写入 builtin_urls.txt 失败: %v", err)
		return err
	}
	return nil
}

func parseBuiltinLine(line string) (isPaused bool, platform string, roomID string, customName string, rawURL string, flags BuiltinTaskFlags) {
	return ParseLine(line)
}

// rebuildBuiltinLineWithFlags 在名单行上写回/更新录屏截屏后缀
func rebuildBuiltinLineWithFlags(trimmedLine string, flags BuiltinTaskFlags) string {
	return RebuildLineWithFlags(trimmedLine, flags)
}

var errAnchorExists = errors.New("直播间已在监控列表中")

// ErrAnchorPersistence 标记名单读取或保存失败，调用者不得发布未落盘的状态。
var ErrAnchorPersistence = errors.New("更新内置监控名单失败")

// syncBuiltinAnchorToTxt 旧控制台 add 保留重复添加即恢复的约定。AI insert 只新增，
// 判重和写入持有同一把名单锁，不依赖有无活跃监控协程。
func syncBuiltinAnchorToTxt(action string, platform, roomID string, rawLine string) error {
	builtinAnchorLinesMutex.Lock()
	defer builtinAnchorLinesMutex.Unlock()

	if action == "insert" {
		key := platform + "_" + roomID
		_, active := builtinActiveTasks.Load(key)
		state, _ := builtinTaskStates.Load(key)
		_, present := builtinStatusMap.Load(key)
		if active || present || state == "running" || state == "paused" {
			return errAnchorExists
		}
	}
	content, err := os.ReadFile("builtin_urls.txt")
	if err != nil && !(os.IsNotExist(err) && (action == "add" || action == "insert")) {
		// 文件存在但读取失败（被占用/权限异常等）时直接放弃，绝不写盘，
		// 否则会把整份名单覆盖成空文件，造成不可逆的数据丢失。
		return err
	}
	var lines []string
	if len(content) > 0 {
		lines = strings.Split(string(content), "\n")
	}

	var newLines []string
	found := false

	for _, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}

		isP, p, rid, _, _, curFlags := parseBuiltinLine(trimmed)
		if p == platform && rid == roomID {
			if action == "insert" {
				return errAnchorExists
			}
			found = true
			if action == "delete" {
				continue
			} else if action == "pause" {
				if !isP {
					newLines = append(newLines, rebuildBuiltinLineWithFlags(trimmed, curFlags))
					// rebuild 已保留 #；若原本未暂停需补上
					if !strings.HasPrefix(newLines[len(newLines)-1], "#") {
						newLines[len(newLines)-1] = "#" + newLines[len(newLines)-1]
					}
				} else {
					newLines = append(newLines, trimmed)
				}
			} else if action == "resume" {
				if isP {
					newLines = append(newLines, strings.TrimSpace(strings.TrimPrefix(trimmed, "#")))
				} else {
					newLines = append(newLines, trimmed)
				}
			} else if action == "add" {
				// 名单里已有该主播（典型为暂停态）时，重复添加按「恢复」处理：
				// 若不加分支直接落空，这行会被整体丢弃——实测添加一个暂停中的主播
				// 会把名单行删掉，重启后主播凭空消失；且 API 层 add 已启动监控，
				// 名单去掉 # 才能与内存运行态一致，否则 3s 后热重载会把任务打回暂停。
				newLines = append(newLines, strings.TrimSpace(strings.TrimPrefix(trimmed, "#")))
			}
		} else {
			newLines = append(newLines, trimmed)
		}
	}

	if !found {
		if (action != "add" && action != "insert") || rawLine == "" {
			return fmt.Errorf("名单中未找到 %s/%s", platform, roomID)
		}
		newLines = append(newLines, strings.TrimSpace(rawLine))
	}

	return writeBuiltinURLsFile([]byte(strings.Join(newLines, "\n") + "\n"))
}

// persistBuiltinFlagsToTxt 将单主播录屏/截屏开关写回 builtin_urls.txt
func persistBuiltinFlagsToTxt(platform, roomID string, flags BuiltinTaskFlags) error {
	builtinAnchorLinesMutex.Lock()
	defer builtinAnchorLinesMutex.Unlock()

	content, err := os.ReadFile("builtin_urls.txt")
	if err != nil {
		return err
	}
	lines := strings.Split(string(content), "\n")
	found, changed := false, false
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		_, p, rid, _, _, _ := parseBuiltinLine(trimmed)
		if p == platform && rid == roomID {
			found = true
			updated := rebuildBuiltinLineWithFlags(trimmed, flags)
			if updated != trimmed {
				lines[i] = updated
				changed = true
			}
		}
	}
	if !found {
		return fmt.Errorf("名单中未找到 %s/%s", platform, roomID)
	}
	if changed {
		return writeBuiltinURLsFile([]byte(strings.TrimRight(strings.Join(lines, "\n"), "\n") + "\n"))
	}
	return nil
}

// ==========================================
// ✨ 新增：抖音短链接无头浏览器深度解析 + HTTP 保底
// ==========================================

// ExtractBuiltinDouyinLiveURL 针对用户输入的短链接，采取无头浏览器和原生HTTP双擎重定向拿取长连接
