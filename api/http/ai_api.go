package httpapi

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"

	"upload/internal/aitools"
	"upload/internal/app"
	"upload/internal/auth"
	"upload/internal/config"
	"upload/internal/fsutil"
	"upload/internal/mcp"
)

func (s *Server) ensureAI() (*aitools.Engine, *mcp.Server) {
	s.aiOnce.Do(func() {
		deps := aitools.Deps{
			BuildStatusData:     s.buildStatusData,
			BuildQueueData:      buildQueueData,
			BuildStatsTrendData: buildStatsTrendData,
			DockerStatus:        func() string { return s.docker.Status() },
			DockerControl:       func(action string) error { return s.docker.Control(action) },
			DockerLogs:          func(lines int) (string, error) { return s.docker.Logs(lines) },
			ReadExtStreamers: func() []aitools.ExternalStreamer {
				raw := getStreamersData()
				out := make([]aitools.ExternalStreamer, 0, len(raw))
				for _, item := range raw {
					out = append(out, aitools.ExternalStreamer{URL: item.URL, Name: item.Name, Active: item.Active})
				}
				return out
			},
			WriteExtStreamers: func(list []aitools.ExternalStreamer, appendOnly bool) error {
				var sb strings.Builder
				for _, st := range list {
					cleanURL := strings.TrimSpace(strings.NewReplacer("\ufeff", "", "\r", "", "\n", "").Replace(st.URL))
					if cleanURL == "" {
						continue
					}
					if !st.Active {
						sb.WriteString("#")
					}
					sb.WriteString(cleanURL)
					cleanName := strings.TrimSpace(strings.NewReplacer("\ufeff", "", "\r", "", "\n", "").Replace(st.Name))
					if cleanName != "" && cleanName != "未命名" {
						sb.WriteString(",主播: " + cleanName)
					}
					sb.WriteString("\n")
				}
				if err := writeStreamers(app.AppCfg().LiveConfigPath, []byte(sb.String()), appendOnly); err != nil {
					return err
				}
				app.BroadcastWS("streamersData", getStreamersData())
				return nil
			},
			ReadExtRawFile: func() (string, error) {
				p := app.AppCfg().LiveConfigPath
				if p == "" {
					return "", fmt.Errorf("未配置 liveConfigPath")
				}
				b, err := os.ReadFile(p)
				if err != nil {
					if os.IsNotExist(err) {
						return "", nil
					}
					return "", err
				}
				return string(b), nil
			},
			RestoreExtRawFile: func(raw string) error {
				p := app.AppCfg().LiveConfigPath
				if p == "" {
					return fmt.Errorf("未配置 liveConfigPath")
				}
				if err := fsutil.AtomicWrite(p, []byte(raw), 0o644); err != nil {
					return err
				}
				app.BroadcastWS("streamersData", getStreamersData())
				return nil
			},
			PoseSummary: func() (any, error) {
				return s.callInternalPoseJSON(http.MethodGet, "/api/v1/pose_training/summary", nil, s.handlePoseTrainingSummary)
			},
			PoseLive: func() (any, error) {
				return s.callInternalPoseJSON(http.MethodGet, "/api/v1/pose_training/live", nil, s.handlePoseTrainingLive)
			},
			PoseClips: func(offset, limit int, q string) (any, error) {
				vals := url.Values{}
				if offset > 0 {
					vals.Set("offset", strconv.Itoa(offset))
				}
				if limit > 0 {
					vals.Set("limit", strconv.Itoa(limit))
				}
				if q != "" {
					vals.Set("q", q)
				}
				return s.callInternalPoseJSON(http.MethodGet, "/api/v1/pose_training/clips?"+vals.Encode(), nil, s.handlePoseTrainingClips)
			},
			PoseClipDetail: func(clip string) (any, error) {
				return s.callInternalPoseJSON(http.MethodGet, "/api/v1/pose_training/clip?clip="+url.QueryEscape(clip), nil, s.handlePoseTrainingClip)
			},
			PoseThumb: func(clip string, idx *int) ([]byte, error) {
				vals := url.Values{"clip": {clip}}
				if idx != nil {
					vals.Set("idx", strconv.Itoa(*idx))
				}
				req := httptest.NewRequest(http.MethodGet, "/api/v1/pose_training/thumb?"+vals.Encode(), nil)
				rec := httptest.NewRecorder()
				s.handlePoseTrainingThumb(rec, req)
				if rec.Code != http.StatusOK {
					return nil, fmt.Errorf("获取姿态抽帧失败 (HTTP %d)", rec.Code)
				}
				return rec.Body.Bytes(), nil
			},
			PoseApplyBest: func() (any, error) {
				return s.callInternalPoseJSON(http.MethodPost, "/api/v1/pose_training/apply_best", nil, s.handlePoseTrainingApplyBest)
			},
			PoseAutoApply: func(enable bool) (any, error) {
				body, _ := json.Marshal(map[string]bool{"enable": enable})
				return s.callInternalPoseJSON(http.MethodPost, "/api/v1/pose_training/auto_apply", body, s.handlePoseTrainingAutoApply)
			},
		}
		s.aiEngine = aitools.NewEngine(app.CfgStore, deps)
		s.mcpServer = mcp.NewServer(s.aiEngine)
	})
	return s.aiEngine, s.mcpServer
}

// AIEngine 暴露 AI 引擎（测试或外部集成用）。
func (s *Server) AIEngine() *aitools.Engine {
	eng, _ := s.ensureAI()
	return eng
}

// callInternalPoseJSON 在进程内安全复用既有姿态训练 Handler，自动绕开前端加密信封。
func (s *Server) callInternalPoseJSON(method, target string, body []byte, fn http.HandlerFunc) (any, error) {
	var bodyReader io.Reader
	if len(body) > 0 {
		bodyReader = strings.NewReader(string(body))
	}
	req := httptest.NewRequest(method, target, bodyReader)
	// 若当前开启了全局加密，临时使用一条一次性进程内会话密钥加解密，保持零代码重复且兼容加密模式
	var aesKey []byte
	if app.AppCfg().EnableEncryption {
		aesKey = []byte("0123456789abcdef0123456789abcdef")
		sid := "internal-ai-pose"
		_ = s.sessionKeys.Put(sid, aesKey)
		defer s.sessionKeys.Delete(sid)
		req.Header.Set("X-Session-Id", sid)
		if len(body) > 0 {
			enc, err := encryptPayload(body, aesKey)
			if err != nil {
				return nil, err
			}
			envBytes, _ := json.Marshal(map[string]string{"encrypted": enc})
			req = httptest.NewRequest(method, target, strings.NewReader(string(envBytes)))
			req.Header.Set("X-Session-Id", sid)
		}
	}
	rec := httptest.NewRecorder()
	fn(rec, req)
	raw := rec.Body.Bytes()
	if aesKey != nil {
		var env struct {
			Encrypted string `json:"encrypted"`
		}
		if json.Unmarshal(raw, &env) == nil && env.Encrypted != "" {
			if dec, err := decryptPayload(env.Encrypted, aesKey); err == nil {
				raw = dec
			}
		}
	}
	var resp struct {
		Code    int    `json:"code"`
		Message string `json:"message"`
		Data    any    `json:"data"`
	}
	if err := json.Unmarshal(raw, &resp); err != nil {
		return nil, fmt.Errorf("解析内部接口响应失败 (HTTP %d)", rec.Code)
	}
	if rec.Code >= 400 || (resp.Code != 0 && resp.Code != 200) {
		return nil, fmt.Errorf("%s", resp.Message)
	}
	return resp.Data, nil
}

func (s *Server) registerAIRoutes(mux *http.ServeMux) {
	mux.HandleFunc("/mcp", s.handleMCP)
	mux.HandleFunc("/api/v1/ai/openapi.json", s.handleAIOpenAPI)
	mux.HandleFunc("/api/v1/ai/actions", s.handleAIListActions)
	mux.HandleFunc("/api/v1/ai/actions/", s.handleAIInvokeAction)
	mux.HandleFunc("/api/v1/ai/config", s.handleAIConfig)
	mux.HandleFunc("/api/v1/ai/keys", s.handleAIKeys)
	mux.HandleFunc("/api/v1/ai/keys/", s.handleAIKeyByID)
	mux.HandleFunc("/api/v1/ai/audit", s.handleAIAudit)
}

// resolveAICaller 解析 AI 请求身份：支持独立 AI API Key (uai_*) 或控制台管理员 Session Token。
func (s *Server) resolveAICaller(r *http.Request, source string) (aitools.Caller, int, string) {
	eng, _ := s.ensureAI()
	token := auth.TokenFromRequest(r)
	if token == "" {
		token = strings.TrimSpace(r.Header.Get("X-API-Key"))
	}
	if token == "" {
		return aitools.Caller{}, http.StatusUnauthorized, "未认证：请提供 Authorization: Bearer <AI_API_KEY> 或管理员令牌"
	}
	if strings.HasPrefix(token, "uai_") {
		caller, limit, err := eng.Keys().Authenticate(token, source)
		if err != nil {
			return aitools.Caller{}, http.StatusUnauthorized, err.Error()
		}
		if !eng.Keys().AllowRate(caller.KeyID, limit) {
			return aitools.Caller{}, http.StatusTooManyRequests, fmt.Sprintf("请求超过该 Key 速率限制（%d 次/分钟）", limit)
		}
		return caller, http.StatusOK, ""
	}
	if s.authSessions.Verify(token) {
		// 管理员会话（如 ucli mcp / ucli ai）默认拥有完整 admin 权限且启用安全确认闸（可通过 --yes 或 confirm_token 走完）
		reqConfirm := true
		if strings.EqualFold(r.Header.Get("X-Skip-Confirm"), "true") {
			reqConfirm = false
		}
		return aitools.Caller{
			KeyID:                        "admin_session",
			KeyName:                      "管理员会话",
			Scope:                        aitools.ScopeAdmin,
			Source:                       source,
			RequireConfirmForDestructive: reqConfirm,
			IsAdminSession:               true,
		}, http.StatusOK, ""
	}
	return aitools.Caller{}, http.StatusUnauthorized, "未认证：令牌无效或已过期"
}

func (s *Server) requireAdminSession(w http.ResponseWriter, r *http.Request) bool {
	token := auth.TokenFromRequest(r)
	if !s.authSessions.Verify(token) {
		s.writeAIMgmtError(w, r, http.StatusUnauthorized, "仅控制台管理员登录会话可管理 AI 密钥与全局开关")
		return false
	}
	return true
}

func (s *Server) handleMCP(w http.ResponseWriter, r *http.Request) {
	if !app.AppCfg().AI.MCPEnabled() {
		writePlainJSON(w, http.StatusServiceUnavailable, map[string]any{
			"ok": false, "error_code": "MCP_DISABLED", "message": "MCP 接口已在系统设置中关闭",
		})
		return
	}
	caller, status, errMsg := s.resolveAICaller(r, "mcp")
	if status != http.StatusOK {
		writePlainJSON(w, status, map[string]any{"ok": false, "error_code": "UNAUTHORIZED", "message": errMsg})
		return
	}
	_, mcpSrv := s.ensureAI()
	mcpSrv.ServeHTTP(w, r, caller)
}

func (s *Server) handleAIOpenAPI(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePlainJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "message": "仅支持 GET"})
		return
	}
	if !app.AppCfg().AI.RESTEnabled() {
		writePlainJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error_code": "REST_DISABLED", "message": "AI REST 接口已关闭"})
		return
	}
	caller, status, errMsg := s.resolveAICaller(r, "rest")
	if status != http.StatusOK {
		writePlainJSON(w, status, map[string]any{"ok": false, "error_code": "UNAUTHORIZED", "message": errMsg})
		return
	}
	scheme := "http"
	if r.TLS != nil || strings.EqualFold(r.Header.Get("X-Forwarded-Proto"), "https") {
		scheme = "https"
	}
	serverURL := ""
	if r.Host != "" {
		serverURL = scheme + "://" + r.Host
	}
	eng, _ := s.ensureAI()
	writePlainJSON(w, http.StatusOK, eng.OpenAPISpec(serverURL, caller.Scope))
}

func (s *Server) handleAIListActions(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		writePlainJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "message": "仅支持 GET"})
		return
	}
	if !app.AppCfg().AI.RESTEnabled() {
		writePlainJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error_code": "REST_DISABLED", "message": "AI REST 接口已关闭"})
		return
	}
	caller, status, errMsg := s.resolveAICaller(r, "rest")
	if status != http.StatusOK {
		writePlainJSON(w, status, map[string]any{"ok": false, "error_code": "UNAUTHORIZED", "message": errMsg})
		return
	}
	eng, _ := s.ensureAI()
	list := eng.ListActions(caller.Scope)
	writePlainJSON(w, http.StatusOK, map[string]any{
		"ok":      true,
		"scope":   caller.Scope,
		"count":   len(list),
		"actions": list,
	})
}

func (s *Server) handleAIInvokeAction(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodPost {
		writePlainJSON(w, http.StatusMethodNotAllowed, map[string]any{"ok": false, "message": "仅支持 POST"})
		return
	}
	if !app.AppCfg().AI.RESTEnabled() {
		writePlainJSON(w, http.StatusServiceUnavailable, map[string]any{"ok": false, "error_code": "REST_DISABLED", "message": "AI REST 接口已关闭"})
		return
	}
	caller, status, errMsg := s.resolveAICaller(r, "rest")
	if status != http.StatusOK {
		writePlainJSON(w, status, map[string]any{"ok": false, "error_code": "UNAUTHORIZED", "message": errMsg})
		return
	}
	actionName := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/ai/actions/"), "/")
	if actionName == "" || strings.Contains(actionName, "/") {
		writePlainJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error_code": "INVALID_ACTION", "message": "请指定有效的 Action 名称"})
		return
	}
	body, err := io.ReadAll(io.LimitReader(r.Body, 4<<20))
	if err != nil {
		writePlainJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error_code": "BAD_BODY", "message": "读取请求体失败"})
		return
	}
	opts := aitools.InvokeOptions{ConfirmToken: strings.TrimSpace(r.Header.Get("X-Confirm-Token"))}
	q, parseErr := url.ParseQuery(r.URL.RawQuery)
	if vals, ok := q["dry_run"]; ok {
		if len(vals) != 1 {
			parseErr = fmt.Errorf("重复字段")
		} else {
			switch strings.ToLower(vals[0]) {
			case "true", "1":
				opts.DryRun = true
			case "false", "0":
			default:
				parseErr = fmt.Errorf("无效布尔值")
			}
		}
	}
	if parseErr != nil {
		writePlainJSON(w, http.StatusBadRequest, map[string]any{"ok": false, "error_code": "INVALID_ARGS", "message": "查询参数无效，dry_run 只接受单个布尔值或 0/1"})
		return
	}
	eng, _ := s.ensureAI()
	res, httpCode := eng.Invoke(r.Context(), caller, actionName, body, opts)
	writePlainJSON(w, httpCode, res)
}

// ---------- 控制台 & CLI 管理端点（智能兼容加密信封与明文 JSON） ----------

func (s *Server) useEncryptedEnvelope(r *http.Request) bool {
	return app.AppCfg().EnableEncryption && strings.TrimSpace(r.Header.Get("X-Session-Id")) != ""
}

func (s *Server) readAIMgmtBody(r *http.Request, dst any) error {
	if s.useEncryptedEnvelope(r) {
		return s.parseEncryptedRequest(r, dst)
	}
	b, err := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(b))) == 0 {
		return nil
	}
	return json.Unmarshal(b, dst)
}

func (s *Server) writeAIMgmtSuccess(w http.ResponseWriter, r *http.Request, data any) {
	if s.useEncryptedEnvelope(r) {
		s.sendJSONSuccess(w, r, data)
		return
	}
	writePlainJSON(w, http.StatusOK, apiResponse{Code: 200, Message: "success", Data: data})
}

func (s *Server) writeAIMgmtError(w http.ResponseWriter, r *http.Request, code int, msg string) {
	if s.useEncryptedEnvelope(r) {
		s.sendJSONError(w, r, code, msg)
		return
	}
	writePlainJSON(w, code, apiResponse{Code: code, Message: msg})
}

func (s *Server) handleAIConfig(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdminSession(w, r) {
		return
	}
	eng, _ := s.ensureAI()
	switch r.Method {
	case http.MethodGet:
		ai := app.AppCfg().AI
		s.writeAIMgmtSuccess(w, r, map[string]any{
			"mcp_enable":           ai.MCPEnabled(),
			"rest_enable":          ai.RESTEnabled(),
			"enable_bpublish":      ai.EnableBPublish,
			"confirm_ttl_seconds":  ai.ConfirmTTLSeconds,
			"audit_retention_days": ai.AuditRetentionDays,
			"key_count":            len(ai.APIKeys),
			"action_count":         len(eng.ListActions(aitools.ScopeAdmin)),
		})
	case http.MethodPut, http.MethodPost:
		var in struct {
			MCPEnable          *bool `json:"mcp_enable"`
			RESTEnable         *bool `json:"rest_enable"`
			EnableBPublish     *bool `json:"enable_bpublish"`
			ConfirmTTLSeconds  *int  `json:"confirm_ttl_seconds"`
			AuditRetentionDays *int  `json:"audit_retention_days"`
		}
		if err := s.readAIMgmtBody(r, &in); err != nil {
			s.writeAIMgmtError(w, r, http.StatusBadRequest, "解析配置失败: "+err.Error())
			return
		}
		if err := app.CfgStore.UpdateAndSave(func(c *config.Config) {
			if in.MCPEnable != nil {
				v := *in.MCPEnable
				c.AI.MCPEnable = &v
			}
			if in.RESTEnable != nil {
				v := *in.RESTEnable
				c.AI.RESTEnable = &v
			}
			if in.EnableBPublish != nil {
				c.AI.EnableBPublish = *in.EnableBPublish
			}
			if in.ConfirmTTLSeconds != nil && *in.ConfirmTTLSeconds >= 30 {
				c.AI.ConfirmTTLSeconds = *in.ConfirmTTLSeconds
			}
			if in.AuditRetentionDays != nil && *in.AuditRetentionDays >= 1 {
				c.AI.AuditRetentionDays = *in.AuditRetentionDays
			}
		}); err != nil {
			s.writeAIMgmtError(w, r, http.StatusInternalServerError, "保存 AI 配置失败: "+err.Error())
			return
		}
		ai := app.AppCfg().AI
		s.writeAIMgmtSuccess(w, r, map[string]any{
			"mcp_enable":           ai.MCPEnabled(),
			"rest_enable":          ai.RESTEnabled(),
			"enable_bpublish":      ai.EnableBPublish,
			"confirm_ttl_seconds":  ai.ConfirmTTLSeconds,
			"audit_retention_days": ai.AuditRetentionDays,
			"action_count":         len(eng.ListActions(aitools.ScopeAdmin)),
		})
	default:
		s.writeAIMgmtError(w, r, http.StatusMethodNotAllowed, "仅支持 GET / PUT")
	}
}

func (s *Server) handleAIKeys(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdminSession(w, r) {
		return
	}
	eng, _ := s.ensureAI()
	switch r.Method {
	case http.MethodGet:
		s.writeAIMgmtSuccess(w, r, eng.Keys().ListKeys())
	case http.MethodPost:
		var in aitools.CreateKeyInput
		if err := s.readAIMgmtBody(r, &in); err != nil {
			s.writeAIMgmtError(w, r, http.StatusBadRequest, "参数解析失败: "+err.Error())
			return
		}
		out, err := eng.Keys().CreateKey(in)
		if err != nil {
			s.writeAIMgmtError(w, r, http.StatusBadRequest, err.Error())
			return
		}
		s.writeAIMgmtSuccess(w, r, out)
	default:
		s.writeAIMgmtError(w, r, http.StatusMethodNotAllowed, "仅支持 GET / POST")
	}
}

func (s *Server) handleAIKeyByID(w http.ResponseWriter, r *http.Request) {
	if !s.requireAdminSession(w, r) {
		return
	}
	id := strings.Trim(strings.TrimPrefix(r.URL.Path, "/api/v1/ai/keys/"), "/")
	if id == "" || strings.Contains(id, "/") {
		s.writeAIMgmtError(w, r, http.StatusBadRequest, "无效的 Key ID")
		return
	}
	eng, _ := s.ensureAI()
	switch r.Method {
	case http.MethodPatch, http.MethodPut:
		var in aitools.UpdateKeyInput
		if err := s.readAIMgmtBody(r, &in); err != nil {
			s.writeAIMgmtError(w, r, http.StatusBadRequest, "参数解析失败: "+err.Error())
			return
		}
		updated, err := eng.Keys().UpdateKey(id, in)
		if err != nil {
			s.writeAIMgmtError(w, r, http.StatusBadRequest, err.Error())
			return
		}
		s.writeAIMgmtSuccess(w, r, updated)
	case http.MethodDelete:
		if err := eng.Keys().DeleteKey(id); err != nil {
			s.writeAIMgmtError(w, r, http.StatusNotFound, err.Error())
			return
		}
		s.writeAIMgmtSuccess(w, r, map[string]any{"deleted": id})
	default:
		s.writeAIMgmtError(w, r, http.StatusMethodNotAllowed, "仅支持 PATCH / DELETE")
	}
}

func (s *Server) handleAIAudit(w http.ResponseWriter, r *http.Request) {
	if r.Method != http.MethodGet {
		s.writeAIMgmtError(w, r, http.StatusMethodNotAllowed, "仅支持 GET")
		return
	}
	caller, status, errMsg := s.resolveAICaller(r, "rest")
	if status != http.StatusOK {
		s.writeAIMgmtError(w, r, status, errMsg)
		return
	}
	_ = caller
	q := r.URL.Query()
	limit, _ := strconv.Atoi(q.Get("limit"))
	if limit <= 0 {
		limit = 50
	}
	onlyErrors := strings.EqualFold(q.Get("only_errors"), "true") || q.Get("only_errors") == "1"
	eng, _ := s.ensureAI()
	s.writeAIMgmtSuccess(w, r, map[string]any{
		"entries":        eng.Audit().List(limit, q.Get("action"), q.Get("key"), onlyErrors),
		"undo_snapshots": eng.Audit().ListUndos(),
	})
}

func writePlainJSON(w http.ResponseWriter, status int, payload any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(payload)
}
