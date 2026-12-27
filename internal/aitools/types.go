// Package aitools 实现 Go Auto Uploader 面向外部 AI 的统一全动作接口引擎。
// 所有 MCP、OpenAPI REST 与 ucli ai 入口共享同一份动作注册表、鉴权、模糊寻址、
// 两阶段确认闸、敏感脱敏、审计日志与写前快照撤销机制。
package aitools

import (
	"context"
	"encoding/json"
	"net/http"
)

// Scope 定义 AI 访问令牌权限级别（递增包含：read < operate < admin）。
type Scope string

const (
	ScopeRead    Scope = "read"
	ScopeOperate Scope = "operate"
	ScopeAdmin   Scope = "admin"
)

// ScopeLevel 返回权限数值权重，未知权限返回 0。
func ScopeLevel(s Scope) int {
	switch s {
	case ScopeRead:
		return 1
	case ScopeOperate:
		return 2
	case ScopeAdmin:
		return 3
	default:
		return 0
	}
}

// Allows 判断当前调用者权限是否满足所需最小权限。
func (s Scope) Allows(required Scope) bool {
	return ScopeLevel(s) >= ScopeLevel(required) && ScopeLevel(required) > 0
}

// RiskLevel 动作风险等级。
type RiskLevel string

const (
	RiskRead        RiskLevel = "read"
	RiskWrite       RiskLevel = "write"
	RiskDestructive RiskLevel = "destructive"
)

// Caller 描述本次调用的身份上下文（来自独立 AI API Key 或控制台管理员 Session）。
type Caller struct {
	KeyID                        string `json:"key_id"`
	KeyName                      string `json:"key_name"`
	Scope                        Scope  `json:"scope"`
	Source                       string `json:"source"` // "mcp" | "rest" | "cli"
	RequireConfirmForDestructive bool   `json:"require_confirm_for_destructive"`
	IsAdminSession               bool   `json:"is_admin_session"`
}

// InvokeOptions 控制单次调用的预演与确认行为。
type InvokeOptions struct {
	DryRun       bool
	ConfirmToken string
}

// ImagePayload 供 MCP 原生图像内容块与 REST Base64 输出的多模态图片载荷。
type ImagePayload struct {
	MimeType   string `json:"mime_type"`
	DataBase64 string `json:"data_base64"`
	FileName   string `json:"file_name,omitempty"`
	UpdatedAt  string `json:"updated_at,omitempty"`
	ByteSize   int    `json:"byte_size,omitempty"`
}

// ActionResult 统一动作执行结果。
type ActionResult struct {
	OK           bool           `json:"ok"`
	Action       string         `json:"action"`
	DryRun       bool           `json:"dry_run,omitempty"`
	Summary      string         `json:"summary,omitempty"`
	Data         any            `json:"data,omitempty"`
	Images       []ImagePayload `json:"images,omitempty"`
	AuditID      string         `json:"audit_id,omitempty"`
	ErrorCode    string         `json:"error_code,omitempty"`
	Message      string         `json:"message,omitempty"`
	Hint         string         `json:"hint,omitempty"`
	Candidates   any            `json:"candidates,omitempty"`
	ConfirmToken string         `json:"confirm_token,omitempty"`
	ConfirmTTL   int            `json:"confirm_ttl_seconds,omitempty"`
	Impact       any            `json:"impact,omitempty"`
}

// ActionError 面向 AI 的机器可读业务错误（带错误码、下一步建议、可选候选消歧或影响清单）。
type ActionError struct {
	HTTPStatus int
	Code       string
	Message    string
	Hint       string
	Candidates any
	Impact     any
}

func (e *ActionError) Error() string { return e.Message }

func errInvalidArgs(msg, hint string) *ActionError {
	return &ActionError{HTTPStatus: http.StatusBadRequest, Code: "INVALID_ARGS", Message: msg, Hint: hint}
}

func errNotFound(msg, hint string) *ActionError {
	return &ActionError{HTTPStatus: http.StatusNotFound, Code: "NOT_FOUND", Message: msg, Hint: hint}
}

func errConflict(msg, hint string) *ActionError {
	return &ActionError{HTTPStatus: http.StatusConflict, Code: "CONFLICT", Message: msg, Hint: hint}
}

func errInternal(msg string) *ActionError {
	return &ActionError{HTTPStatus: http.StatusInternalServerError, Code: "INTERNAL_ERROR", Message: msg}
}

// ActionHandler 单个动作的核心处理函数。
type ActionHandler func(ctx context.Context, call *CallContext) (*ActionResult, error)

// CallContext 传入每个 ActionHandler 的执行上下文。
type CallContext struct {
	AuditID      string
	Undoable     bool
	pendingUndo  *UndoSnapshot
	Engine       *Engine
	Caller       Caller
	Action       string
	RawArgs      json.RawMessage
	DryRun       bool
	ConfirmToken string
}

// DecodeArgs 将入参 JSON 解析到目标结构体，并剔除通用控制字段（confirm_token / dry_run）。
func (c *CallContext) DecodeArgs(dst any) error {
	if len(c.RawArgs) == 0 || string(c.RawArgs) == "null" {
		return nil
	}
	if err := json.Unmarshal(c.RawArgs, dst); err != nil {
		return errInvalidArgs("参数 JSON 解析失败: "+err.Error(), "请对照该 Action 的 input_schema 核对字段名与类型")
	}
	return nil
}

// ActionSpec 单个 AI 动作的完整自描述定义（同时驱动 MCP tools/list、OpenAPI 3.1 与权限校验）。
type ActionSpec struct {
	Name        string         `json:"name"`
	Domain      string         `json:"domain"`
	Title       string         `json:"title"`
	Description string         `json:"description"`
	Scope       Scope          `json:"scope"`
	Risk        RiskLevel      `json:"risk"`
	InputSchema map[string]any `json:"input_schema"`
	// ConditionalConfirm 当动作非默认高危、但按具体入参（如批量 ≥5 人或切换视频水印）需要确认时由 handler 触发，
	// 而 Risk == RiskDestructive 时默认走确认检查。
	OptionalFeature string        `json:"optional_feature,omitempty"` // 如 "bpublish"
	Handler         ActionHandler `json:"-"`
}

// ExternalStreamer 外置录制引擎（URL_config.ini）主播条目。
type ExternalStreamer struct {
	URL    string `json:"url"`
	Name   string `json:"name"`
	Active bool   `json:"active"`
}

// Deps 注入来自 api/http 与外置控制器的外部能力，避免包循环依赖。
type Deps struct {
	BuildStatusData     func() map[string]any
	BuildQueueData      func() map[string]any
	BuildStatsTrendData func() map[string]any
	DockerStatus        func() string
	DockerControl       func(action string) error
	DockerLogs          func(lines int) (string, error)
	ReadExtStreamers    func() []ExternalStreamer
	WriteExtStreamers   func(list []ExternalStreamer, appendOnly bool) error
	ReadExtRawFile      func() (string, error)
	RestoreExtRawFile   func(raw string) error
	PoseSummary         func() (any, error)
	PoseLive            func() (any, error)
	PoseClips           func(offset, limit int, q string) (any, error)
	PoseClipDetail      func(clip string) (any, error)
	PoseThumb           func(clip string, idx *int) ([]byte, error)
	PoseApplyBest       func() (any, error)
	PoseAutoApply       func(enable bool) (any, error)
}
