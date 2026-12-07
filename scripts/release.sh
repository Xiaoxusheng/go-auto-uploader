#!/usr/bin/env bash
# Go Auto Uploader 标准化 SemVer 发版脚本（Linux / macOS / Git Bash）
#
# 用法示例：
#   ./scripts/release.sh --bump minor --dry-run
#   ./scripts/release.sh --bump patch
#   ./scripts/release.sh --version v2.6.0
#   ./scripts/release.sh --bump minor --auto-changelog --dry-run

set -euo pipefail

BUMP=""
VERSION=""
PRERELEASE=""
REMOTE="origin"
BRANCH="main"
ALLOW_BRANCH=0
AUTO_CHANGELOG=0
SKIP_CHECKS=0
NO_PUSH=0
DRY_RUN=0

usage() {
  cat <<'EOF'
用法: ./scripts/release.sh [选项]
  --bump <major|minor|patch>  按 SemVer 自动递增版本号
  --version <vX.Y.Z>          显式指定版本号（必须严格大于最新 Tag）
  --pre <label>               附加预发布标识（如 rc.1）
  --remote <name>             远端名（默认 origin）
  --branch <name>             允许发版的分支（默认 main）
  --allow-branch              允许在非 main 分支发版
  --auto-changelog            CHANGELOG 缺失目标版本时自动生成草稿并退出等待审阅
  --skip-checks               跳过 vet/test/交叉编译门禁（不推荐）
  --no-push                   仅打本地附注 Tag，不推送远端
  --dry-run                   仅演练校验并预览动作，不创建 Tag、不推送
EOF
}

while [[ $# -gt 0 ]]; do
  case "$1" in
    --bump) BUMP="${2:-}"; shift 2 ;;
    --version) VERSION="${2:-}"; shift 2 ;;
    --pre) PRERELEASE="${2:-}"; shift 2 ;;
    --remote) REMOTE="${2:-}"; shift 2 ;;
    --branch) BRANCH="${2:-}"; shift 2 ;;
    --allow-branch) ALLOW_BRANCH=1; shift ;;
    --auto-changelog) AUTO_CHANGELOG=1; shift ;;
    --skip-checks) SKIP_CHECKS=1; shift ;;
    --no-push) NO_PUSH=1; shift ;;
    --dry-run) DRY_RUN=1; shift ;;
    -h|--help) usage; exit 0 ;;
    *) echo "[ERROR] 未知参数: $1" >&2; usage; exit 1 ;;
  esac
done

fail() { echo "[ERROR] $*" >&2; exit 1; }
step() { echo -e "\n==> $*"; }
ok()   { echo "  [OK] $*"; }

REPO_ROOT="$(git rev-parse --show-toplevel 2>/dev/null || true)"
[[ -n "$REPO_ROOT" ]] || fail "当前目录不是 Git 仓库"
cd "$REPO_ROOT"

[[ -n "$BUMP" || -n "$VERSION" ]] || fail "请指定 --bump <major|minor|patch> 或 --version <vX.Y.Z>"
[[ -z "$BUMP" || -z "$VERSION" ]] || fail "--bump 与 --version 不可同时指定"

step "1. 检查分支与工作区状态"
CUR_BRANCH="$(git rev-parse --abbrev-ref HEAD)"
[[ "$CUR_BRANCH" != "HEAD" ]] || fail "当前处于 detached HEAD"
if [[ "$ALLOW_BRANCH" -ne 1 && "$CUR_BRANCH" != "$BRANCH" ]]; then
  fail "当前分支为 '$CUR_BRANCH'，默认仅在 '$BRANCH' 发版（需要放行请加 --allow-branch）"
fi
git diff --quiet || fail "工作区存在未提交改动，请先提交"
git diff --cached --quiet || fail "暂存区存在未提交改动，请先提交"
ok "分支 '$CUR_BRANCH' 工作区干净"

step "2. 同步远端标签并计算目标版本号"
if [[ "$NO_PUSH" -ne 1 ]]; then
  git fetch --tags "$REMOTE" "$CUR_BRANCH"
  BEHIND="$(git rev-list --count "HEAD..${REMOTE}/${CUR_BRANCH}" 2>/dev/null || echo 0)"
  [[ "$BEHIND" -eq 0 ]] || fail "本地落后 ${REMOTE}/${CUR_BRANCH} 共 ${BEHIND} 个提交，请先同步"
  ok "已与 ${REMOTE}/${CUR_BRANCH} 对齐"
fi

LATEST_TAG="$(git tag -l 'v*' --sort=-v:refname | grep -E '^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$' | head -n 1 || true)"

if [[ -n "$VERSION" ]]; then
  [[ "$VERSION" == v* ]] || VERSION="v${VERSION}"
  [[ "$VERSION" =~ ^v(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)\.(0|[1-9][0-9]*)(-[0-9A-Za-z.-]+)?$ ]] || fail "版本号 '$VERSION' 不符合 SemVer 2.0 规范"
  TARGET_TAG="$VERSION"
else
  if [[ -z "$LATEST_TAG" ]]; then
    MAJ=0; MIN=1; PAT=0
  else
    BASE="${LATEST_TAG#v}"
    BASE="${BASE%%-*}"
    IFS='.' read -r MAJ MIN PAT <<< "$BASE"
    case "$BUMP" in
      major) MAJ=$((MAJ + 1)); MIN=0; PAT=0 ;;
      minor) MIN=$((MIN + 1)); PAT=0 ;;
      patch) PAT=$((PAT + 1)) ;;
      *) fail "非法 --bump 值: $BUMP（仅支持 major/minor/patch）" ;;
    esac
  fi
  TARGET_TAG="v${MAJ}.${MIN}.${PAT}"
  [[ -z "$PRERELEASE" ]] || TARGET_TAG="${TARGET_TAG}-${PRERELEASE}"
fi

if [[ -n "$LATEST_TAG" ]]; then
  TOP="$(printf '%s\n%s\n' "$LATEST_TAG" "$TARGET_TAG" | sort -V | tail -n 1)"
  [[ "$TARGET_TAG" != "$LATEST_TAG" && "$TOP" == "$TARGET_TAG" ]] || fail "目标版本 $TARGET_TAG 必须严格大于当前最新标签 $LATEST_TAG"
fi
[[ -z "$(git tag -l "$TARGET_TAG")" ]] || fail "标签 $TARGET_TAG 已存在"
ok "版本递增: ${LATEST_TAG:-(无)} -> $TARGET_TAG"

step "3. 校验 CHANGELOG.md 与提交范围"
RANGE="${LATEST_TAG:+${LATEST_TAG}..}HEAD"
COMMIT_COUNT="$(git rev-list --no-merges --count "$RANGE")"
[[ "$COMMIT_COUNT" -gt 0 ]] || fail "自 $LATEST_TAG 以来没有新提交"
ok "包含 $COMMIT_COUNT 个非合并提交（范围: $RANGE）"

if ! grep -Eq "^##+ \[${TARGET_TAG//./\\.}\]" CHANGELOG.md 2>/dev/null; then
  if [[ "$AUTO_CHANGELOG" -eq 1 ]]; then
    TODAY="$(date +%Y-%m-%d)"
    echo "[WARN] CHANGELOG.md 缺少 [$TARGET_TAG] 章节，草稿如下："
    echo "### [$TARGET_TAG] - $TODAY"
    git log "$RANGE" --no-merges --pretty=format:'* %s (%h)'
    echo ""
    [[ "$DRY_RUN" -eq 1 ]] || fail "请将上述内容审阅后写入 CHANGELOG.md 并提交，再重新执行发版"
  else
    fail "CHANGELOG.md 缺少 '### [$TARGET_TAG] - YYYY-MM-DD' 章节（可加 --auto-changelog 查看草稿）"
  fi
else
  ok "CHANGELOG.md 已包含 [$TARGET_TAG]"
fi

if [[ "$SKIP_CHECKS" -ne 1 ]]; then
  step "4. 隐私扫描与质量门禁（vet / test / 交叉编译）"
  FORBIDDEN="$(git ls-files | grep -E '^(\.agent/|_diag/|deploy_server/|AGENTS\.md$|\.zcodeignore$|docs/HANDOFF|docs/POSE_GATE_SERVER_RUNBOOK|(continuous|manual)_training\.ps1$|training_relay\.ps1$)' || true)"
  [[ -z "$FORBIDDEN" ]] || fail "检测到不应公开的内部/私有文件被纳入 Git 跟踪：$FORBIDDEN"
  if git diff "$RANGE" -- cmd/ api/ internal/ web/ scripts/ docs/ | grep -E '^\+[^+]' | grep -Eq 'ghp_[0-9A-Za-z]{20,}|github_pat_[0-9A-Za-z_]{20,}|BEGIN (RSA|OPENSSH|EC) PRIVATE KEY|AKIA[0-9A-Z]{16}'; then
    fail "隐私红线扫描命中凭据特征，已中止发版"
  fi
  ok "内部文件隔离与隐私红线扫描通过"

  go vet ./...
  ok "go vet 通过"
  go test -count=1 ./...
  ok "go test 全量通过"

  BUILD_TIME="$(date -u +%Y-%m-%dT%H:%M:%SZ)"
  LDFLAGS="-w -s -X main.Version=${TARGET_TAG} -X main.BuildTime=${BUILD_TIME}"
  TMP_BIN="$(mktemp)"
  trap 'rm -f "$TMP_BIN"' EXIT
  CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -trimpath -ldflags "$LDFLAGS" -o "$TMP_BIN" ./cmd/uploader
  ok "Linux amd64 (CGO_ENABLED=0) 交叉编译通过"
fi

TAG_MSG="$(printf 'Release %s\n\n变更范围: %s\n' "$TARGET_TAG" "$RANGE"; git log "$RANGE" --no-merges -n 25 --pretty=format:'- %s (%h)')"

step "5. 创建附注标签并推送"
if [[ "$DRY_RUN" -eq 1 ]]; then
  echo "[DRY-RUN] 未实际创建 Tag 或推送："
  echo "  git tag -a $TARGET_TAG -m <Release Notes>"
  [[ "$NO_PUSH" -eq 1 ]] || echo "  git push $REMOTE $CUR_BRANCH && git push $REMOTE $TARGET_TAG"
  echo "--- 附注标签内容预览 ---"
  echo "$TAG_MSG"
  exit 0
fi

git tag -a "$TARGET_TAG" -m "$TAG_MSG"
ok "已创建附注标签 $TARGET_TAG"

if [[ "$NO_PUSH" -ne 1 ]]; then
  git push "$REMOTE" "$CUR_BRANCH"
  git push "$REMOTE" "$TARGET_TAG"
  ok "已推送 $CUR_BRANCH 与 $TARGET_TAG 至 $REMOTE"
fi

echo -e "\n发版完成: $TARGET_TAG (HEAD=$(git rev-parse --short HEAD))"
