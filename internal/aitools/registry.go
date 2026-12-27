package aitools

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"
	"net/http"
	"sort"
	"strings"
	"sync"
	"time"

	"upload/internal/app"
	"upload/internal/config"
)

// Engine 统一管理全部 AI Action 注册、权限校验、确认闸、审计与 OpenAPI 导出。
type Engine struct {
	writeMu sync.Mutex // 串行化写操作的快照、执行和提交。
	store   *config.Store
	deps    Deps
	keys    *KeyManager
	confirm *ConfirmStore
	audit   *AuditStore
	actions map[string]*ActionSpec
	order   []string
}

// NewEngine 构建并注册全部 10 大业务域共 45 个 AI Action。
func NewEngine(store *config.Store, deps Deps) *Engine {
	if store == nil {
		store = app.CfgStore
	}
	e := &Engine{
		store:   store,
		deps:    deps,
		keys:    NewKeyManager(store),
		confirm: NewConfirmStore(),
		audit: NewAuditStore(func() string {
			return store.Get().DataDirPath()
		}),
		actions: make(map[string]*ActionSpec, 48),
	}
	e.audit.SetRetentionDays(func() int { return store.Get().AI.AuditRetentionDays })
	e.registerSystemActions()
	e.registerUploadActions()
	e.registerRecorderActions()
	e.registerFileActions()
	e.registerHighlightAndPoseActions()
	e.registerExternalActions()
	e.registerAuditAndBiliActions()
	return e
}

// Keys 暴露 API Key 管理器。
func (e *Engine) Keys() *KeyManager { return e.keys }

// Audit 暴露审计与撤销管理器。
func (e *Engine) Audit() *AuditStore { return e.audit }

// Store 返回关联的统一配置仓库。
func (e *Engine) Store() *config.Store { return e.store }

func (e *Engine) register(spec ActionSpec) {
	if _, exists := e.actions[spec.Name]; exists {
		panic("duplicate AI action: " + spec.Name)
	}
	// 自动为所有支持写/高危的 Action 注入通用可选控制字段说明（dry_run / confirm_token）
	if spec.InputSchema == nil {
		spec.InputSchema = map[string]any{"type": "object", "properties": map[string]any{}}
	}
	if spec.Risk != RiskRead {
		props, _ := spec.InputSchema["properties"].(map[string]any)
		if props == nil {
			props = map[string]any{}
			spec.InputSchema["properties"] = props
		}
		if _, ok := props["dry_run"]; !ok {
			props["dry_run"] = map[string]any{
				"type":        "boolean",
				"description": "可选：设为 true 时仅预演影响范围而不实际落盘/执行",
			}
		}
		if spec.Risk == RiskDestructive || spec.Name == "recorder_batch_anchors" || spec.Name == "recorder_patch_config" || spec.Name == "external_streamers_manage" || spec.Name == "config_patch_global" {
			if _, ok := props["confirm_token"]; !ok {
				props["confirm_token"] = map[string]any{
					"type":        "string",
					"description": "高危动作两阶段确认码：首次调用返回 CONFIRMATION_REQUIRED 后，经用户口头确认再传入该 token 执行",
				}
			}
		}
	}
	cp := spec
	e.actions[spec.Name] = &cp
	e.order = append(e.order, spec.Name)
}

func (e *Engine) isFeatureEnabled(spec *ActionSpec) bool {
	if spec.OptionalFeature == "" {
		return true
	}
	if spec.OptionalFeature == "bpublish" {
		return e.store.Get().AI.EnableBPublish
	}
	return true
}

// ListActions 返回指定 Scope 有权调用的全部 Action（保持注册顺序）。
func (e *Engine) ListActions(scope Scope) []*ActionSpec {
	out := make([]*ActionSpec, 0, len(e.order))
	for _, name := range e.order {
		spec := e.actions[name]
		if !e.isFeatureEnabled(spec) {
			continue
		}
		if scope != "" && !scope.Allows(spec.Scope) {
			continue
		}
		out = append(out, spec)
	}
	return out
}

// GetAction 按名称查询单个 Action 定义。
func (e *Engine) GetAction(name string) (*ActionSpec, bool) {
	spec, ok := e.actions[name]
	if !ok || !e.isFeatureEnabled(spec) {
		return nil, false
	}
	return spec, true
}

// Invoke 统一执行入口：权限检查 → 参数解包（提取通用 dry_run / confirm_token）→ 执行 → 审计落盘。
func (e *Engine) Invoke(ctx context.Context, caller Caller, actionName string, rawArgs json.RawMessage, opts InvokeOptions) (*ActionResult, int) {
	started := time.Now()
	auditID := NewAuditID()

	spec, ok := e.GetAction(actionName)
	if !ok {
		return &ActionResult{
			OK:        false,
			Action:    actionName,
			ErrorCode: "ACTION_NOT_FOUND",
			Message:   fmt.Sprintf("未找到动作 %q（或对应可选功能未启用）", actionName),
			Hint:      "请先查看可用 Action 列表（MCP tools/list 或 GET /api/v1/ai/actions）",
		}, http.StatusNotFound
	}

	if !caller.Scope.Allows(spec.Scope) {
		res := &ActionResult{
			OK:        false,
			Action:    actionName,
			ErrorCode: "FORBIDDEN_SCOPE",
			Message:   fmt.Sprintf("当前令牌权限 (%s) 不足，执行 %s 需要至少 %s 权限", caller.Scope, actionName, spec.Scope),
			Hint:      "请在控制台「AI 接入」中签发更高 Scope 的 API Key，或提示用户提升权限",
		}
		e.recordAudit(auditID, started, caller, actionName, opts.DryRun, rawArgs, res, false)
		return res, http.StatusForbidden
	}

	// 从 rawArgs 顶层提取并剥离通用控制字段 dry_run / confirm_token，保证参数哈希稳定
	cleanArgs, dryRun, confirmTok, parseErr := extractControlFields(rawArgs, opts)
	if parseErr != nil {
		res := &ActionResult{Action: actionName, AuditID: auditID, ErrorCode: "INVALID_ARGS", Message: parseErr.Error()}
		e.recordAudit(auditID, started, caller, actionName, dryRun, nil, res, false)
		return res, http.StatusBadRequest
	}
	if spec.Risk != RiskRead && !dryRun && spec.OptionalFeature != "bpublish" {
		e.writeMu.Lock()
		defer e.writeMu.Unlock()
		if ctx.Err() != nil {
			return &ActionResult{Action: actionName, AuditID: auditID, ErrorCode: "CANCELED", Message: "请求已取消，未执行操作"}, http.StatusRequestTimeout
		}
	}

	call := &CallContext{
		Engine:       e,
		AuditID:      auditID,
		Caller:       caller,
		Action:       actionName,
		RawArgs:      cleanArgs,
		DryRun:       dryRun,
		ConfirmToken: confirmTok,
	}

	res, err := spec.Handler(ctx, call)
	if call.pendingUndo != nil {
		if saveErr := call.FinishUndo(err == nil && (res == nil || res.OK)); saveErr != nil {
			err = errInternal("撤销快照提交失败，请核对当前状态再操作: " + saveErr.Error())
		}
	}
	if err != nil {
		var ae *ActionError
		if errors.As(err, &ae) {
			out := &ActionResult{
				OK:         false,
				Action:     actionName,
				DryRun:     dryRun,
				AuditID:    auditID,
				ErrorCode:  ae.Code,
				Message:    ae.Message,
				Hint:       ae.Hint,
				Candidates: ae.Candidates,
				Impact:     ae.Impact,
			}
			e.recordAudit(auditID, started, caller, actionName, dryRun, cleanArgs, out, false)
			status := ae.HTTPStatus
			if status == 0 {
				status = http.StatusBadRequest
			}
			return out, status
		}
		out := &ActionResult{
			OK:        false,
			Action:    actionName,
			DryRun:    dryRun,
			AuditID:   auditID,
			ErrorCode: "EXECUTION_ERROR",
			Message:   err.Error(),
		}
		e.recordAudit(auditID, started, caller, actionName, dryRun, cleanArgs, out, false)
		return out, http.StatusInternalServerError
	}

	if res == nil {
		res = &ActionResult{OK: true, Action: actionName}
	}
	res.Action = actionName
	res.AuditID = auditID
	if dryRun {
		res.DryRun = true
	}

	e.recordAudit(auditID, started, caller, actionName, dryRun, cleanArgs, res, call.Undoable)
	if !res.OK {
		if res.ErrorCode == "CONFIRMATION_REQUIRED" {
			return res, http.StatusConflict
		}
		return res, http.StatusBadRequest
	}
	return res, http.StatusOK
}

// CheckDestructiveConfirm 对高危操作执行两阶段口头确认检查。
// 返回 (nil, true) 表示可以继续真正执行；返回 (*ActionResult, false) 表示需要中断并向 AI 返回确认码或预演结果。
func (c *CallContext) CheckDestructiveConfirm(summary string, impact any) (*ActionResult, bool) {
	return c.confirmTargets(summary, impact, impact)
}

// 同时绑定用户输入与解析后的目标。对外只展示摘要时，仍要校验完整清单。
func (c *CallContext) confirmTargets(summary string, impact, targets any) (*ActionResult, bool) {
	if c.DryRun {
		return &ActionResult{
			OK:      true,
			DryRun:  true,
			Summary: "[预演模式] " + summary,
			Impact:  impact,
			Data:    impact,
		}, false
	}
	if !c.Caller.RequireConfirmForDestructive {
		return nil, true
	}
	canonical, err := json.Marshal([]any{json.RawMessage(canonicalJSON(c.RawArgs)), targets})
	if err != nil {
		return &ActionResult{ErrorCode: "INTERNAL_ERROR", Message: "无法校验操作目标，已停止执行"}, false
	}
	argsHash := hashNormalizedArgs(c.Action, canonical)
	if c.ConfirmToken != "" {
		if err := c.Engine.confirm.Consume(c.ConfirmToken, c.Caller.KeyID, c.Action, argsHash); err != nil {
			return &ActionResult{
				OK:        false,
				ErrorCode: "CONFIRM_TOKEN_INVALID",
				Message:   err.Error(),
				Hint:      "请不要传旧的 confirm_token，重新发起一次该操作获取新确认码，并向用户确认后再执行",
			}, false
		}
		return nil, true
	}
	ttlSec := c.Engine.store.Get().AI.ConfirmTTLSeconds
	if ttlSec <= 0 {
		ttlSec = 180
	}
	tok, err := c.Engine.confirm.Issue(c.Caller.KeyID, c.Action, argsHash, time.Duration(ttlSec)*time.Second)
	if err != nil {
		return &ActionResult{
			OK:        false,
			ErrorCode: "INTERNAL_ERROR",
			Message:   "签发确认码失败: " + err.Error(),
		}, false
	}
	return &ActionResult{
		OK:           false,
		ErrorCode:    "CONFIRMATION_REQUIRED",
		Message:      "该操作属于高危/大范围变更，需要用户确认后才能执行：" + summary,
		Hint:         fmt.Sprintf("请把影响范围清晰展示给用户，待用户回复确认后，原样携带相同参数并附加 confirm_token=%q 在 %d 秒内重新调用 %s。", tok, ttlSec, c.Action),
		ConfirmToken: tok,
		ConfirmTTL:   ttlSec,
		Impact:       impact,
	}, false
}

func (e *Engine) recordAudit(auditID string, started time.Time, caller Caller, action string, dryRun bool, rawArgs json.RawMessage, res *ActionResult, undoable bool) {
	if err := e.audit.Append(AuditEntry{
		ID:         auditID,
		Time:       started.Format(time.RFC3339),
		Source:     caller.Source,
		KeyID:      caller.KeyID,
		KeyName:    caller.KeyName,
		Scope:      string(caller.Scope),
		Action:     action,
		DryRun:     dryRun,
		OK:         res.OK,
		ErrorCode:  res.ErrorCode,
		Summary:    firstNonEmpty(res.Summary, res.Message),
		ArgsBrief:  sanitizeArgsForAudit(rawArgs),
		DurationMs: time.Since(started).Milliseconds(),
		Undoable:   undoable,
	}); err != nil {
		log.Printf("[AI] 审计写入失败 (%s): %v", auditID, err)
	}
}

func firstNonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}

func extractControlFields(raw json.RawMessage, opts InvokeOptions) (json.RawMessage, bool, string, error) {
	dryRun := opts.DryRun
	confirmTok := strings.TrimSpace(opts.ConfirmToken)
	raw = bytes.TrimSpace(raw)
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage("{}"), dryRun, confirmTok, nil
	}
	// 使用 RawMessage 保留大整数的精度，拒绝歧义字段，避免预演被静默降级为真实执行。
	dec := json.NewDecoder(bytes.NewReader(raw))
	first, err := dec.Token()
	if err != nil || first != json.Delim('{') || !json.Valid(raw) {
		return nil, dryRun, "", fmt.Errorf("动作参数必须是 JSON 对象")
	}
	m := map[string]json.RawMessage{}
	for dec.More() {
		token, err := dec.Token()
		k, ok := token.(string)
		if !ok || err != nil {
			return nil, dryRun, "", fmt.Errorf("动作参数名称无效")
		}
		if _, dup := m[k]; dup {
			return nil, dryRun, "", fmt.Errorf("动作参数字段重复")
		}
		if (strings.EqualFold(k, "dry_run") || strings.EqualFold(k, "dryRun")) && k != "dry_run" {
			return nil, dryRun, "", fmt.Errorf("预演字段请使用 dry_run")
		}
		var v json.RawMessage
		if err := dec.Decode(&v); err != nil {
			return nil, dryRun, "", fmt.Errorf("动作参数值无效")
		}
		m[k] = v
	}
	if v, ok := m["dry_run"]; ok {
		if string(v) != "true" && string(v) != "false" {
			return nil, dryRun, "", fmt.Errorf("dry_run 必须是布尔值")
		}
		dryRun = dryRun || string(v) == "true"
	}
	if v, ok := m["confirm_token"]; ok {
		var tok string
		if string(v) == "null" || json.Unmarshal(v, &tok) != nil {
			return nil, dryRun, "", fmt.Errorf("confirm_token 必须是字符串")
		}
		tok = strings.TrimSpace(tok)
		if confirmTok != "" && confirmTok != tok {
			return nil, dryRun, "", fmt.Errorf("确认码不一致")
		}
		confirmTok = tok
	}
	delete(m, "dry_run")
	delete(m, "confirm_token")
	b, err := json.Marshal(m)
	return b, dryRun, confirmTok, err
}

func canonicalJSON(raw json.RawMessage) []byte {
	var v any
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.UseNumber()
	if err := dec.Decode(&v); err != nil {
		return raw
	}
	b, err := json.Marshal(v)
	if err != nil {
		return raw
	}
	return b
}

// OpenAPISpec 根据当前注册表动态生成标准 OpenAPI 3.1.0 文档（可直接导入 Dify / Coze / n8n / GPT Actions）。
func (e *Engine) OpenAPISpec(serverURL string, scope Scope) map[string]any {
	paths := make(map[string]any)
	specs := e.ListActions(scope)
	for _, sp := range specs {
		p := "/api/v1/ai/actions/" + sp.Name
		paths[p] = map[string]any{
			"post": map[string]any{
				"operationId": sp.Name,
				"summary":     sp.Title,
				"description": fmt.Sprintf("[%s | scope:%s | risk:%s] %s", sp.Domain, sp.Scope, sp.Risk, sp.Description),
				"tags":        []string{sp.Domain},
				"parameters": []map[string]any{
					{
						"name":        "dry_run",
						"in":          "query",
						"required":    false,
						"description": "设为 true 时仅预演影响范围而不实际落盘/执行",
						"schema":      map[string]any{"type": "boolean"},
					},
				},
				"requestBody": map[string]any{
					"required": false,
					"content": map[string]any{
						"application/json": map[string]any{
							"schema": sp.InputSchema,
						},
					},
				},
				"responses": map[string]any{
					"200": map[string]any{"description": "执行成功（ActionResult）"},
					"409": map[string]any{"description": "需要二次确认（CONFIRMATION_REQUIRED）或主播歧义消解（AMBIGUOUS_TARGET）"},
				},
			},
		}
	}
	servers := []map[string]any{}
	if strings.TrimSpace(serverURL) != "" {
		servers = append(servers, map[string]any{"url": strings.TrimRight(serverURL, "/")})
	}
	// 收集去重标签
	tagSeen := map[string]bool{}
	tags := make([]map[string]string, 0)
	for _, sp := range specs {
		if !tagSeen[sp.Domain] {
			tagSeen[sp.Domain] = true
			tags = append(tags, map[string]string{"name": sp.Domain})
		}
	}
	sort.Slice(tags, func(i, j int) bool { return tags[i]["name"] < tags[j]["name"] })

	return map[string]any{
		"openapi": "3.1.0",
		"info": map[string]any{
			"title":       "Go Auto Uploader AI Actions API",
			"version":     "1.0.0",
			"description": "面向外部 AI / Agent / 自动化的直播录制与归档全动作标准接口（所有写动作均为 Patch 增量语义，支持 dry_run 与两阶段确认）。",
		},
		"servers": servers,
		"tags":    tags,
		"components": map[string]any{
			"securitySchemes": map[string]any{
				"BearerAuth": map[string]any{
					"type":         "http",
					"scheme":       "bearer",
					"bearerFormat": "AI API Key (uai_...)",
				},
			},
		},
		"security": []map[string]any{{"BearerAuth": []string{}}},
		"paths":    paths,
	}
}
