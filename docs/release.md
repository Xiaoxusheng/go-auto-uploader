# 发版与版本号规范

本仓库采用 **Semantic Versioning 2.0.0（SemVer）** 与自动化发版脚本统一管理版本，禁止手工随意打轻量 Tag 或跳过测试直接发版。

## 1. 版本号规范（`vMAJOR.MINOR.PATCH`）

所有正式版本 Tag 必须以小写 `v` 开头，格式为 `vX.Y.Z`（预发布可选 `-rc.1` / `-beta.1`）：

| 递增位 | 参数 | 适用场景 | 示例 |
| --- | --- | --- | --- |
| **MAJOR** (`X`) | `-Bump major` | 不兼容旧配置/接口/数据格式的破坏性变更，需人工迁移 | `v2.6.0` → `v3.0.0` |
| **MINOR** (`Y`) | `-Bump minor` | 向后兼容的新功能（新平台、新录制/弹幕能力、新配置项、控制台新能力） | `v2.5.9` → `v2.6.0` |
| **PATCH** (`Z`) | `-Bump patch` | 仅 Bug 修复、性能/稳定性加固、安全补丁或文档/文案修正 | `v2.6.0` → `v2.6.1` |

规则要点：
- 新版本号必须**严格大于**当前仓库最新 `v*` Tag，严禁删除或覆盖已发布的历史 Tag。
- 每次发版前，`CHANGELOG.md` 顶部必须包含对应 `### [vX.Y.Z] - YYYY-MM-DD` 章节（写明用户可感知的变更、修复与升级注意点）。
- 仅在 `main` 分支对已通过全量门禁的稳定提交打附注 Tag（`git tag -a`），严禁使用轻量 Tag。

## 2. 标准发版流程

推荐使用仓库自带的发版脚本（自动完成分支检查、工作区检查、远端对齐、SemVer 校验、`CHANGELOG.md` 校验、隐私红线扫描、`go vet`、全量 `go test`、跨平台构建验证、附注 Tag 创建与推送）：

### Windows（PowerShell）

```powershell
# 1. 先演练一遍，确认目标版本号、提交清单与门禁全通过（不改 Tag、不推送）
.\scripts\release.ps1 -Bump minor -DryRun

# 2. 若 CHANGELOG.md 尚未补齐目标版本，可自动生成按 feat/fix 分类的草稿：
.\scripts\release.ps1 -Bump minor -AutoChangelog

# 3. 润色并提交 CHANGELOG.md 后，正式打 Tag 并推送触发 GitHub Actions Release：
.\scripts\release.ps1 -Bump minor
# 或显式指定版本号：
.\scripts\release.ps1 -Version v2.6.0
```

### Linux / macOS / Git Bash

```bash
# 演练
./scripts/release.sh --bump minor --dry-run

# 正式发版
./scripts/release.sh --bump minor
# 或显式指定版本号
./scripts/release.sh --version v2.6.0
```

## 3. 推送 Tag 后的自动化流水线

推送 `v*` Tag 后，[`.github/workflows/ci.yml`](../.github/workflows/ci.yml) 会自动执行：
1. **Vet & Test**：在 `ubuntu-latest`（Go 1.25）上执行 `go vet ./...` 与全量 `go test ./...`。
2. **Build Matrix**：以 `CGO_ENABLED=0` 静态构建 Linux / Windows / macOS（`amd64` / `arm64`，排除 `windows/arm64`），注入 `-X main.Version=vX.Y.Z -X main.BuildTime=...`，生成 `.tar.gz` 与 `.sha256`。
3. **Auto Release**：自动创建 GitHub Release 并附带全平台产物、校验文件与提交日志。
