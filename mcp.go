package main

import (
	"bufio"
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"log"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
)

const (
	mcpServerName    = "mashu"
	mcpServerVersion = "1.0.0"

	rpcErrParse          = -32700
	rpcErrInvalidRequest = -32600
	rpcErrMethodNotFound = -32601
	rpcErrInvalidParams  = -32602
	rpcErrInternal       = -32603
)

var supportedMCPProtocolVersions = []string{"2025-06-18", "2025-03-26", "2024-11-05"}

type rpcRequest struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method"`
	Params  json.RawMessage `json:"params,omitempty"`
}

type rpcError struct {
	Code    int    `json:"code"`
	Message string `json:"message"`
	Data    any    `json:"data,omitempty"`
}

type rpcResponse struct {
	JSONRPC string          `json:"jsonrpc"`
	ID      json.RawMessage `json:"id"`
	Result  any             `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type mcpPrincipal struct {
	User   User
	Scopes []string
	APIKey string
}

type mcpCallContext struct {
	Ctx        context.Context
	Internal   http.Handler
	Principal  mcpPrincipal
	RemoteAddr string
	XRealIP    string
	ToolName   string
}

type mcpTool struct {
	Name        string
	Description string
	InputSchema map[string]any
	AdminOnly   bool
	AnyScopes   []string
	AllScopes   []string
	Run         func(c mcpCallContext, args json.RawMessage) (any, *rpcError)
}

var (
	mcpTools     []mcpTool
	mcpToolIndex map[string]mcpTool
)

func init() {
	mcpTools = buildMCPTools()
	mcpToolIndex = make(map[string]mcpTool, len(mcpTools))
	for _, t := range mcpTools {
		mcpToolIndex[t.Name] = t
	}
}

func (p mcpPrincipal) hasScope(scope string) bool {
	return slices.Contains(p.Scopes, scope)
}

func (p mcpPrincipal) canUse(t mcpTool) bool {
	if t.AdminOnly && !p.User.Admin {
		return false
	}
	for _, s := range t.AllScopes {
		if !p.hasScope(s) {
			return false
		}
	}
	if len(t.AnyScopes) > 0 {
		ok := false
		for _, s := range t.AnyScopes {
			if p.hasScope(s) {
				ok = true
				break
			}
		}
		if !ok {
			return false
		}
	}
	return true
}

func filterMCPTools(p mcpPrincipal) []map[string]any {
	out := make([]map[string]any, 0, len(mcpTools))
	for _, t := range mcpTools {
		if !p.canUse(t) {
			continue
		}
		out = append(out, map[string]any{
			"name":        t.Name,
			"description": t.Description,
			"inputSchema": t.InputSchema,
		})
	}
	return out
}

func negotiateMCPVersion(requested string) string {
	if slices.Contains(supportedMCPProtocolVersions, requested) {
		return requested
	}
	return "2025-03-26"
}

const mcpAuthQuery = `SELECT u.id,u.name,u.email,u.team,u.admin,u.disabled,u.expires,
	g.modules,g.quota,g.link_quota,g.max_visits,
	coalesce(array_to_string(t.scopes,','),'legacy'),
	coalesce(t.parent_hash,'')
	FROM users u JOIN teams g ON g.id=u.team JOIN tokens t ON t.owner=u.id
	WHERE t.kind='api' AND t.hash=$1
	  AND (t.expires=0 OR t.expires>$2)
	  AND (t.ip='' OR t.ip=$3)
	  AND NOT u.disabled
	  AND (u.expires=0 OR u.expires>$4)`

func (a *app) authenticateMCP(ctx context.Context, rawKey, clientIP string) (mcpPrincipal, bool) {
	if a == nil || a.db == nil || rawKey == "" {
		return mcpPrincipal{}, false
	}
	hash := digest(rawKey)
	nowUnix := a.now().Unix()
	var u User
	var rawScopes, parentHash string
	err := a.db.QueryRowContext(ctx, mcpAuthQuery, hash, nowUnix, clientIP, nowUnix).Scan(
		&u.ID, &u.Name, &u.Email, &u.Team, &u.Admin, &u.Disabled, &u.Expires,
		&u.Modules, &u.Quota, &u.LinkQuota, &u.MaxVisits, &rawScopes, &parentHash,
	)
	if err != nil || !u.can("api") {
		return mcpPrincipal{}, false
	}
	if parentHash != "" {
		var parentOK bool
		err = a.db.QueryRowContext(ctx, `SELECT EXISTS(
			SELECT 1 FROM tokens
			WHERE hash=$1 AND kind='api' AND owner=$2
			  AND (expires=0 OR expires>$3)
			  AND (ip='' OR ip=$4)
		)`, parentHash, u.ID, nowUnix, clientIP).Scan(&parentOK)
		if err != nil || !parentOK {
			return mcpPrincipal{}, false
		}
	}
	var scopes []string
	if rawScopes == "legacy" {
		scopes = legacyScopes(u)
	} else if rawScopes != "" {
		scopes = strings.Split(rawScopes, ",")
	}
	allowed := u.grants()
	scopes = slices.DeleteFunc(scopes, func(s string) bool { return !slices.Contains(allowed, s) })
	return mcpPrincipal{User: u, Scopes: scopes, APIKey: rawKey}, true
}

func invokeAPI(ctx context.Context, internal http.Handler, method, targetPath string, body []byte, contentType, apiKey, remoteAddr, xRealIP, toolName string) (int, http.Header, []byte) {
	if remoteAddr == "" {
		remoteAddr = "127.0.0.1:0"
	}
	var rBody io.Reader
	if body != nil {
		rBody = bytes.NewReader(body)
	}
	req := httptest.NewRequest(method, "http://127.0.0.1"+targetPath, rBody).WithContext(context.WithValue(ctx, mcpAuditKey{}, toolName))
	req.RemoteAddr = remoteAddr
	req.Header.Set("Authorization", "Bearer "+apiKey)
	if contentType != "" {
		req.Header.Set("Content-Type", contentType)
	}
	if xRealIP != "" {
		req.Header.Set("X-Real-IP", xRealIP)
	}
	rec := httptest.NewRecorder()
	internal.ServeHTTP(rec, req)
	return rec.Code, rec.Header(), rec.Body.Bytes()
}

func invokeJSON(c mcpCallContext, method, targetPath string, payload any) (int, []byte) {
	var body []byte
	contentType := ""
	if payload != nil {
		b, err := json.Marshal(payload)
		if err != nil {
			panic(err)
		}
		body = b
		contentType = "application/json"
	}
	status, _, respBody := invokeAPI(c.Ctx, c.Internal, method, targetPath, body, contentType, c.Principal.APIKey, c.RemoteAddr, c.XRealIP, c.ToolName)
	return status, respBody
}

func mcpTextContent(text string) map[string]any {
	return map[string]any{"type": "text", "text": text}
}

func mcpToolError(msg string) map[string]any {
	return map[string]any{
		"content": []any{mcpTextContent(msg)},
		"isError": true,
	}
}

func mcpAPIResult(status int, body []byte) map[string]any {
	trimmed := bytes.TrimSpace(body)
	if status >= 400 {
		var errObj struct {
			Error string `json:"error"`
		}
		msg := string(trimmed)
		if json.Unmarshal(trimmed, &errObj) == nil && errObj.Error != "" {
			msg = errObj.Error
		}
		return mcpToolError(fmt.Sprintf("HTTP %d: %s", status, msg))
	}
	var pretty bytes.Buffer
	text := string(trimmed)
	if len(trimmed) > 0 && json.Indent(&pretty, trimmed, "", "  ") == nil {
		text = pretty.String()
	}
	if text == "" {
		text = "{}"
	}
	return map[string]any{
		"content": []any{mcpTextContent(text)},
		"isError": false,
	}
}

func decodeToolArgs[T any](raw json.RawMessage, dst *T) *rpcError {
	if len(bytes.TrimSpace(raw)) == 0 {
		raw = []byte("{}")
	}
	dec := json.NewDecoder(bytes.NewReader(raw))
	dec.DisallowUnknownFields()
	if err := dec.Decode(dst); err != nil {
		return &rpcError{Code: rpcErrInvalidParams, Message: "参数格式无效: " + err.Error()}
	}
	if err := dec.Decode(new(any)); err != io.EOF {
		return &rpcError{Code: rpcErrInvalidParams, Message: "参数包含多余内容"}
	}
	return nil
}

func validatePathSeg(seg, label string) (string, *rpcError) {
	seg = strings.TrimSpace(seg)
	if seg == "" || strings.ContainsAny(seg, "/\\?#%") {
		return "", &rpcError{Code: rpcErrInvalidParams, Message: label + "无效"}
	}
	return url.PathEscape(seg), nil
}

func appendRevisionQuery(path string, projectID, version int) string {
	q := url.Values{}
	if projectID > 0 {
		q.Set("project", strconv.Itoa(projectID))
	}
	if version > 0 {
		q.Set("version", strconv.Itoa(version))
	}
	if encoded := q.Encode(); encoded != "" {
		return path + "?" + encoded
	}
	return path
}

func (a *app) mcpHTTPHandler(internal http.Handler) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		switch r.Method {
		case http.MethodDelete:
			w.WriteHeader(http.StatusNoContent)
			return
		case http.MethodPost:
		default:
			w.Header().Set("Allow", "POST, DELETE")
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusMethodNotAllowed)
			_ = json.NewEncoder(w).Encode(object{"error": "仅支持 POST 与 DELETE 方法"})
			return
		}

		authHeader := r.Header.Get("Authorization")
		if !strings.HasPrefix(authHeader, "Bearer ") {
			w.Header().Set("WWW-Authenticate", `Bearer realm="mashu"`)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(object{"error": "请提供有效的 Bearer API 密钥"})
			return
		}
		bearer := strings.TrimSpace(strings.TrimPrefix(authHeader, "Bearer "))
		principal, ok := a.authenticateMCP(r.Context(), bearer, ipOf(r))
		if !ok {
			w.Header().Set("WWW-Authenticate", `Bearer realm="mashu"`)
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusUnauthorized)
			_ = json.NewEncoder(w).Encode(object{"error": "API 密钥无效、已过期或受 IP 限制"})
			return
		}

		r.Body = http.MaxBytesReader(w, r.Body, 10<<20)
		payload, err := io.ReadAll(r.Body)
		if err != nil {
			w.Header().Set("Content-Type", "application/json; charset=utf-8")
			w.WriteHeader(http.StatusRequestEntityTooLarge)
			_ = json.NewEncoder(w).Encode(rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: rpcErrInvalidRequest, Message: "请求内容过大或不完整"},
			})
			return
		}

		respBytes, hasBody := handleMCPMessage(r.Context(), internal, principal, r.RemoteAddr, r.Header.Get("X-Real-IP"), payload)
		if !hasBody {
			w.WriteHeader(http.StatusAccepted)
			return
		}
		w.Header().Set("Content-Type", "application/json; charset=utf-8")
		w.WriteHeader(http.StatusOK)
		_, _ = w.Write(respBytes)
	}
}

func runMCPCommand(args []string) {
	log.SetOutput(os.Stderr)
	fs := flag.NewFlagSet("mcp", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	keyFlag := fs.String("key", os.Getenv("MCP_API_KEY"), "API key (or set MCP_API_KEY)")
	if err := fs.Parse(args); err != nil {
		os.Exit(2)
	}
	apiKey := strings.TrimSpace(*keyFlag)
	if apiKey == "" {
		log.Fatal("请通过 -key 参数或 MCP_API_KEY 环境变量提供 API 密钥")
	}
	a, err := openApp(os.Getenv("DATABASE_URL"), env("PUBLIC_URL", "http://"+env("ADDR", "127.0.0.1:8080")))
	if err != nil {
		log.Fatal(err)
	}
	defer a.db.Close()
	muxHandler := a.routes()
	if err := a.serveMCPStdio(context.Background(), os.Stdin, os.Stdout, apiKey, muxHandler); err != nil {
		log.Fatal(err)
	}
}

func (a *app) serveMCPStdio(ctx context.Context, in io.Reader, out io.Writer, apiKey string, internal http.Handler) error {
	scanner := bufio.NewScanner(in)
	scanner.Buffer(make([]byte, 64*1024), 16<<20)
	for scanner.Scan() {
		line := bytes.TrimSpace(scanner.Bytes())
		if len(line) == 0 {
			continue
		}
		principal, ok := a.authenticateMCP(ctx, apiKey, "127.0.0.1")
		var respBytes []byte
		var hasBody bool
		if !ok {
			respBytes = encodeUnauthorizedStdio(line)
			hasBody = len(respBytes) > 0
		} else {
			respBytes, hasBody = handleMCPMessage(ctx, internal, principal, "127.0.0.1:0", "", line)
		}
		if hasBody {
			if _, err := out.Write(append(respBytes, '\n')); err != nil {
				return err
			}
		}
	}
	return scanner.Err()
}

func encodeUnauthorizedStdio(raw []byte) []byte {
	var req rpcRequest
	if json.Unmarshal(raw, &req) == nil && strings.HasPrefix(req.Method, "notifications/") && len(req.ID) == 0 {
		return nil
	}
	id := req.ID
	if len(id) == 0 {
		id = json.RawMessage("null")
	}
	b, _ := json.Marshal(rpcResponse{
		JSONRPC: "2.0",
		ID:      id,
		Error:   &rpcError{Code: rpcErrInvalidRequest, Message: "API 密钥无效、已撤销或不可用"},
	})
	return b
}

func handleMCPMessage(ctx context.Context, internal http.Handler, principal mcpPrincipal, remoteAddr, xRealIP string, payload []byte) ([]byte, bool) {
	trimmed := bytes.TrimSpace(payload)
	if len(trimmed) == 0 {
		b, _ := json.Marshal(rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: rpcErrInvalidRequest, Message: "空请求"},
		})
		return b, true
	}
	if trimmed[0] == '[' {
		var batch []json.RawMessage
		if err := json.Unmarshal(trimmed, &batch); err != nil {
			b, _ := json.Marshal(rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: rpcErrParse, Message: "JSON 解析失败"},
			})
			return b, true
		}
		if len(batch) == 0 {
			b, _ := json.Marshal(rpcResponse{
				JSONRPC: "2.0",
				ID:      json.RawMessage("null"),
				Error:   &rpcError{Code: rpcErrInvalidRequest, Message: "空批量请求"},
			})
			return b, true
		}
		responses := make([]rpcResponse, 0, len(batch))
		for _, item := range batch {
			if resp := dispatchSingleRPC(ctx, internal, principal, remoteAddr, xRealIP, item); resp != nil {
				responses = append(responses, *resp)
			}
		}
		if len(responses) == 0 {
			return nil, false
		}
		b, _ := json.Marshal(responses)
		return b, true
	}
	resp := dispatchSingleRPC(ctx, internal, principal, remoteAddr, xRealIP, trimmed)
	if resp == nil {
		return nil, false
	}
	b, _ := json.Marshal(resp)
	return b, true
}

func dispatchSingleRPC(ctx context.Context, internal http.Handler, principal mcpPrincipal, remoteAddr, xRealIP string, raw json.RawMessage) *rpcResponse {
	var req rpcRequest
	if err := json.Unmarshal(raw, &req); err != nil {
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      json.RawMessage("null"),
			Error:   &rpcError{Code: rpcErrParse, Message: "JSON 解析失败"},
		}
	}
	if req.JSONRPC != "2.0" || req.Method == "" {
		id := req.ID
		if len(id) == 0 {
			id = json.RawMessage("null")
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      id,
			Error:   &rpcError{Code: rpcErrInvalidRequest, Message: "无效的 JSON-RPC 2.0 请求"},
		}
	}
	if strings.HasPrefix(req.Method, "notifications/") && len(req.ID) == 0 {
		return nil
	}
	id := req.ID
	if len(id) == 0 {
		// Notification for a non-notifications/* method or malformed request without ID:
		// If it's notifications/* with null ID? No, standard notifications omit ID.
		if strings.HasPrefix(req.Method, "notifications/") {
			return nil
		}
		id = json.RawMessage("null")
	}

	switch req.Method {
	case "initialize":
		var params struct {
			ProtocolVersion string `json:"protocolVersion"`
		}
		if len(bytes.TrimSpace(req.Params)) > 0 {
			_ = json.Unmarshal(req.Params, &params)
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      id,
			Result: map[string]any{
				"protocolVersion": negotiateMCPVersion(params.ProtocolVersion),
				"capabilities": map[string]any{
					"tools": map[string]any{
						"listChanged": false,
					},
				},
				"serverInfo": map[string]any{
					"name":    mcpServerName,
					"version": mcpServerVersion,
				},
				"instructions": "码枢（Mashu）动态活码与短链路由中枢 MCP 服务。所有操作严格受当前 API 密钥的权限范围、额度、有效期与 IP 白名单约束。",
			},
		}
	case "ping":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      id,
			Result:  map[string]any{},
		}
	case "tools/list":
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      id,
			Result: map[string]any{
				"tools": filterMCPTools(principal),
			},
		}
	case "tools/call":
		var params struct {
			Name      string          `json:"name"`
			Arguments json.RawMessage `json:"arguments"`
		}
		if err := decodeToolArgs(req.Params, &params); err != nil {
			return &rpcResponse{JSONRPC: "2.0", ID: id, Error: err}
		}
		if params.Name == "" {
			return &rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: rpcErrInvalidParams, Message: "缺少工具名称"}}
		}
		tool, ok := mcpToolIndex[params.Name]
		if !ok {
			return &rpcResponse{JSONRPC: "2.0", ID: id, Error: &rpcError{Code: rpcErrInvalidParams, Message: "未知工具: " + params.Name}}
		}
		cc := mcpCallContext{
			Ctx:        ctx,
			Internal:   internal,
			Principal:  principal,
			RemoteAddr: remoteAddr,
			XRealIP:    xRealIP,
			ToolName:   tool.Name,
		}
		res, rpcErr := tool.Run(cc, params.Arguments)
		if rpcErr != nil {
			return &rpcResponse{JSONRPC: "2.0", ID: id, Error: rpcErr}
		}
		return &rpcResponse{JSONRPC: "2.0", ID: id, Result: res}
	default:
		if len(req.ID) == 0 {
			return nil
		}
		return &rpcResponse{
			JSONRPC: "2.0",
			ID:      id,
			Error:   &rpcError{Code: rpcErrMethodNotFound, Message: "不支持的方法: " + req.Method},
		}
	}
}

type mcpTargetInput struct {
	ID          string `json:"id"`
	Label       string `json:"label"`
	Group       string `json:"group"`
	URL         string `json:"url"`
	Image       string `json:"image"`
	Device      string `json:"device"`
	Disabled    bool   `json:"disabled"`
	Limit       int    `json:"limit"`
	MemberLimit int    `json:"member_limit"`
	AutoManaged bool   `json:"auto_managed"`
}

func toGoTargets(in []mcpTargetInput) []Target {
	if in == nil {
		return nil
	}
	out := make([]Target, len(in))
	for i, t := range in {
		out[i] = Target{
			ID:          t.ID,
			Label:       t.Label,
			Group:       t.Group,
			URL:         t.URL,
			Image:       t.Image,
			Device:      t.Device,
			Disabled:    t.Disabled,
			Limit:       t.Limit,
			MemberLimit: t.MemberLimit,
			AutoManaged: t.AutoManaged,
		}
	}
	return out
}

type mcpProjectInput struct {
	Kind            string           `json:"kind"`
	Title           string           `json:"title"`
	Slug            string           `json:"slug"`
	Note            string           `json:"note"`
	Mode            string           `json:"mode"`
	Audience        string           `json:"audience"`
	Fallback        string           `json:"fallback"`
	Merge           string           `json:"merge"`
	Hours           string           `json:"hours"`
	Cover           string           `json:"cover"`
	Domain          string           `json:"domain"`
	Entry           string           `json:"entry"`
	Landing         string           `json:"landing"`
	Pool            []string         `json:"pool"`
	Blocked         []string         `json:"blocked"`
	Disabled        bool             `json:"disabled"`
	Sticky          bool             `json:"sticky"`
	Notify          bool             `json:"notify"`
	Tabs            bool             `json:"tabs"`
	ShowMemberCount bool             `json:"show_member_count"`
	QRStyle         string           `json:"qr_style"`
	Expires         int64            `json:"expires"`
	Limit           int              `json:"limit"`
	Version         int              `json:"version"`
	ProjectID       int              `json:"project_id"`
	Targets         []mcpTargetInput `json:"targets"`
}

func (in mcpProjectInput) toProject() Project {
	return Project{
		Kind:            in.Kind,
		Title:           in.Title,
		Slug:            in.Slug,
		Note:            in.Note,
		Mode:            in.Mode,
		Audience:        in.Audience,
		Fallback:        in.Fallback,
		Merge:           in.Merge,
		Hours:           in.Hours,
		Cover:           in.Cover,
		Domain:          in.Domain,
		Entry:           in.Entry,
		Landing:         in.Landing,
		Pool:            in.Pool,
		Blocked:         in.Blocked,
		Disabled:        in.Disabled,
		Sticky:          in.Sticky,
		Notify:          in.Notify,
		Tabs:            in.Tabs,
		ShowMemberCount: in.ShowMemberCount,
		QRStyle:         in.QRStyle,
		Expires:         in.Expires,
		Limit:           in.Limit,
		Version:         in.Version,
		ProjectID:       in.ProjectID,
		Targets:         toGoTargets(in.Targets),
	}
}

func objSchema(props map[string]any, required ...string) map[string]any {
	s := map[string]any{
		"type":                 "object",
		"properties":           props,
		"additionalProperties": false,
	}
	if len(required) > 0 {
		s["required"] = required
	}
	return s
}

func targetArraySchema() map[string]any {
	return map[string]any{
		"type":        "array",
		"description": "目标列表（群活码可提供 image/url 或开启 auto_managed 占位待同步，客服码可提供 image 或 url，渠道码、短网址必须提供 url）",
		"items": objSchema(map[string]any{
			"id":           map[string]any{"type": "string", "description": "已有目标 ID（更新项目时保留）"},
			"label":        map[string]any{"type": "string", "description": "目标名称或客服微信号"},
			"group":        map[string]any{"type": "string", "description": "分组标签名称（开启 tabs 时必填，例如：微信、支付宝）"},
			"url":          map[string]any{"type": "string", "description": "目标网址（http/https）"},
			"image":        map[string]any{"type": "string", "description": "二维码图片地址或 /media/... 素材路径"},
			"device":       map[string]any{"type": "string", "enum": []string{"", "iOS", "Android", "Windows", "Mac", "Linux", "Other"}, "description": "设备分流规则（仅 mode 为 device 时生效）"},
			"disabled":     map[string]any{"type": "boolean", "description": "是否停用此目标"},
			"limit":        map[string]any{"type": "integer", "minimum": 0, "description": "单目标访问/展示次数上限（0 表示不限，按打开页面计次，与群人数上限互不影响）"},
			"member_limit": map[string]any{"type": "integer", "minimum": 0, "description": "群人数上限（仅群活码有效，按插件同步的真实群人数切群；0 表示不按人数切群，微信群扫码入群上限为 200 人）"},
			"auto_managed": map[string]any{"type": "boolean", "description": "是否由同步插件自动上传二维码（仅群活码有效；为 true 时可留空 image 和 url，上传前不参与公开分流）"},
		}),
	}
}

func projectPropsSchema(includeSlug, includeKind, includeRevision bool) map[string]any {
	props := map[string]any{
		"title":    map[string]any{"type": "string", "description": "项目标题（100 字以内）"},
		"note":     map[string]any{"type": "string", "description": "页面说明（展示给访客）"},
		"mode":     map[string]any{"type": "string", "enum": []string{"sequence", "round", "random", "device"}, "description": "分流模式"},
		"audience": map[string]any{"type": "string", "enum": []string{"", "wechat", "ios", "android", "mobile", "desktop", "qq", "douyin"}, "description": "允许访问的设备或应用"},
		"fallback": map[string]any{"type": "string", "description": "无法访问或达上限时的备用网址"},
		"merge":    map[string]any{"type": "string", "description": "并流目标群活码短码（仅 group 可用）"},
		"hours":    map[string]any{"type": "string", "description": "客服在线时间，格式 HH:MM-HH:MM"},
		"cover":    map[string]any{"type": "string", "description": "封面图片 URL 或 /media/... 路径"},
		"domain":   map[string]any{"type": "string", "description": "短链域名（需已在系统设置配置）"},
		"entry":    map[string]any{"type": "string", "description": "入口域名"},
		"landing":  map[string]any{"type": "string", "description": "落地域名"},
		"pool":     map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "轮询落地域名列表（仅 short 可用，需留空 landing）"},
		"blocked":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "禁止访问的 IP 列表"},
		"disabled": map[string]any{"type": "boolean", "description": "是否停用项目"},
		"sticky":   map[string]any{"type": "boolean", "description": "开启 7 天同浏览器固定目标去重"},
		"notify":            map[string]any{"type": "boolean", "description": "达到访问/群人数上限或群活码同步节点离线时触发通知"},
		"tabs":              map[string]any{"type": "boolean", "description": "开启分组标签页展示（仅 group 和 service 支持，按目标 group 分组切换）"},
		"show_member_count": map[string]any{"type": "boolean", "description": "是否在公开落地页展示已同步的当前群人数（仅 group 支持，默认关闭）"},
		"qr_style":          map[string]any{"type": "string", "enum": []string{"", "wechat", "emerald", "dots", "amber", "coral"}, "description": "群活码二维码样式（仅 group 支持：wechat 微信经典黑、emerald 翡翠新韵、dots 科技圆点风、amber 鎏金黑爵、coral 霞光律动）"},
		"expires":           map[string]any{"type": "integer", "minimum": 0, "description": "到期时间戳（Unix 秒，0 表示长期有效）"},
		"limit":    map[string]any{"type": "integer", "minimum": 0, "description": "总访问上限（0 表示不限）"},
		"targets":  targetArraySchema(),
	}
	if includeKind {
		props["kind"] = map[string]any{"type": "string", "enum": []string{"group", "service", "channel", "short"}, "description": "项目模块类型"}
	}
	if includeSlug {
		props["slug"] = map[string]any{"type": "string", "description": "自定义短码（3-48 位字母数字下划线连字符，留空自动生成）"}
	}
	if includeRevision {
		props["version"] = map[string]any{"type": "integer", "minimum": 1, "description": "当前项目版本号（防并发冲突必填）"}
		props["project_id"] = map[string]any{"type": "integer", "minimum": 0, "description": "项目内部编号 ProjectID"}
	}
	return props
}

func anyReadScopes() []string {
	return []string{"group:read", "service:read", "channel:read", "short:read"}
}
func anyCreateScopes() []string {
	return []string{"group:create", "service:create", "channel:create", "short:create"}
}
func anyUpdateScopes() []string {
	return []string{"group:update", "service:update", "channel:update", "short:update"}
}
func anyStatusScopes() []string {
	return []string{"group:status", "service:status", "channel:status", "short:status"}
}
func anyResetScopes() []string {
	return []string{"group:reset", "service:reset", "channel:reset", "short:reset"}
}
func anyDeleteScopes() []string {
	return []string{"group:delete", "service:delete", "channel:delete", "short:delete"}
}
func anyStatsScopes() []string {
	return []string{"group:stats", "service:stats", "channel:stats", "short:stats"}
}

func buildMCPTools() []mcpTool {
	return []mcpTool{
		{
			Name:        "get_account",
			Description: "获取当前 API 密钥所属账号信息、可用域名列表与有效权限范围。",
			InputSchema: objSchema(map[string]any{}),
			AllScopes:   []string{"account:read"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct{}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodGet, "/api/account", nil)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "change_password",
			Description: "修改当前账号密码（成功后会撤销全部现有会话与 API 密钥）。",
			InputSchema: objSchema(map[string]any{
				"current":  map[string]any{"type": "string", "description": "当前密码"},
				"password": map[string]any{"type": "string", "description": "新密码（10 至 72 字节）"},
			}, "current", "password"),
			AllScopes: []string{"account:password"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Current  string `json:"current"`
					Password string `json:"password"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/auth/password", object{"Current": in.Current, "Password": in.Password})
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "list_projects",
			Description: "列出当前密钥获授权查看的项目列表，支持按模块类型或标题/短码关键字过滤。",
			InputSchema: objSchema(map[string]any{
				"kind":  map[string]any{"type": "string", "enum": []string{"group", "service", "channel", "short"}, "description": "按模块类型过滤"},
				"query": map[string]any{"type": "string", "description": "按标题或短码关键字模糊过滤"},
			}),
			AnyScopes: anyReadScopes(),
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Kind  string `json:"kind"`
					Query string `json:"query"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				if in.Kind != "" && !slices.Contains(kinds, in.Kind) {
					return nil, &rpcError{Code: rpcErrInvalidParams, Message: "无效的项目类型: " + in.Kind}
				}
				status, body := invokeJSON(c, http.MethodGet, "/api/projects", nil)
				if status >= 400 || (in.Kind == "" && strings.TrimSpace(in.Query) == "") {
					return mcpAPIResult(status, body), nil
				}
				var items []Project
				if err := json.Unmarshal(body, &items); err != nil {
					return mcpAPIResult(status, body), nil
				}
				qLower := strings.ToLower(strings.TrimSpace(in.Query))
				filtered := make([]Project, 0, len(items))
				for _, p := range items {
					if in.Kind != "" && p.Kind != in.Kind {
						continue
					}
					if qLower != "" && !strings.Contains(strings.ToLower(p.Title+p.Slug), qLower) {
						continue
					}
					filtered = append(filtered, p)
				}
				b, _ := json.Marshal(filtered)
				return mcpAPIResult(status, b), nil
			},
		},
		{
			Name:        "get_project",
			Description: "查询单个项目详情及最近 500 组访问来源明细。",
			InputSchema: objSchema(map[string]any{
				"slug":       map[string]any{"type": "string", "description": "项目短码"},
				"project_id": map[string]any{"type": "integer", "minimum": 1, "description": "可选，校对 ProjectID"},
				"version":    map[string]any{"type": "integer", "minimum": 1, "description": "可选，校对版本号"},
			}, "slug"),
			AnyScopes: anyReadScopes(),
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Slug      string `json:"slug"`
					ProjectID int    `json:"project_id"`
					Version   int    `json:"version"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				escSlug, rpcErr := validatePathSeg(in.Slug, "短码")
				if rpcErr != nil {
					return nil, rpcErr
				}
				status, body := invokeJSON(c, http.MethodGet, appendRevisionQuery("/api/projects/"+escSlug, in.ProjectID, in.Version), nil)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "create_project",
			Description: "创建一个新的群活码、客服码、渠道码或短网址项目。",
			InputSchema: objSchema(projectPropsSchema(true, true, false), "kind", "title"),
			AnyScopes:   anyCreateScopes(),
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in mcpProjectInput
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/projects", in.toProject())
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "update_project",
			Description: "完整更新指定短码的项目配置与目标列表（需传入当前 version 防冲突；修改 disabled 还需 status 权限）。",
			InputSchema: objSchema(projectPropsSchema(true, true, true), "slug", "kind", "title", "version"),
			AnyScopes:   anyUpdateScopes(),
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in mcpProjectInput
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				escSlug, rpcErr := validatePathSeg(in.Slug, "短码")
				if rpcErr != nil {
					return nil, rpcErr
				}
				p := in.toProject()
				p.Slug = ""
				status, body := invokeJSON(c, http.MethodPut, "/api/projects/"+escSlug, p)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "sync_group_target",
			Description: "原子同步群活码单个子目标的二维码图片/链接与真实群人数（需携带协调节点标识与目标租约或自动建群票据），支持旧素材 30 分钟宽限延迟回收与按人数上限切群。",
			InputSchema: objSchema(map[string]any{
				"slug":                   map[string]any{"type": "string", "description": "群活码项目短码"},
				"worker_id":              map[string]any{"type": "string", "description": "同步节点标识"},
				"external_key":           map[string]any{"type": "string", "description": "外部群标识（如 xxx@chatroom，必填且为租约主键）"},
				"target_id":              map[string]any{"type": "string", "description": "可选，已有目标 ID"},
				"create_if_missing":      map[string]any{"type": "boolean", "description": "未匹配到目标时是否自动追加新子目标"},
				"label":                  map[string]any{"type": "string", "description": "可选，同步目标名称"},
				"group":                  map[string]any{"type": "string", "description": "可选，分组标签名称"},
				"member_count":           map[string]any{"type": "integer", "minimum": 0, "description": "当前真实群人数"},
				"member_limit":           map[string]any{"type": "integer", "minimum": 0, "description": "群人数上限（0 表示不按人数切群）"},
				"member_source":          map[string]any{"type": "string", "enum": []string{"memory", "database"}, "description": "群人数来源（传入 member_count 时必填）"},
				"qr_image_base64":        map[string]any{"type": "string", "description": "群二维码图片 base64（JPG/PNG/GIF）"},
				"qr_url":                 map[string]any{"type": "string", "description": "群二维码短链（未提供图片时服务端自动生成二维码 PNG）"},
				"qr_image_hash":          map[string]any{"type": "string", "description": "可选，图片 SHA-256，用于判重免重传"},
				"qr_note":                map[string]any{"type": "string", "description": "可选，二维码有效期说明"},
				"qr_expires_at":          map[string]any{"type": "integer", "minimum": 0, "description": "可选，二维码预计过期时间戳（Unix 秒）"},
				"cleanup_old_asset":      map[string]any{"type": "boolean", "description": "替换二维码后是否将未引用旧素材转入 30 分钟宽限延迟回收队列（默认 true）"},
				"lease_epoch":            map[string]any{"type": "integer", "minimum": 1, "description": "常规同步必填：来自 /api/sync/poll 的租约围栏号"},
				"lease_token":            map[string]any{"type": "string", "description": "常规同步必填：来自 /api/sync/poll 的租约令牌"},
				"auto_create_claim_token": map[string]any{"type": "string", "description": "提交自动建群时必填（与租约二选一）：来自 /sync/auto-create/claim 的建群票据"},
				"auto_create_group_name":  map[string]any{"type": "string", "description": "可选，自动建群作用域分组名"},
			}, "slug", "worker_id", "external_key"),
			AllScopes: []string{"group:update"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Slug                 string  `json:"slug"`
					WorkerID             string  `json:"worker_id"`
					TargetID             string  `json:"target_id"`
					ExternalKey          string  `json:"external_key"`
					CreateIfMissing      bool    `json:"create_if_missing"`
					Label                *string `json:"label"`
					Group                *string `json:"group"`
					MemberCount          *int    `json:"member_count"`
					MemberLimit          *int    `json:"member_limit"`
					MemberSource         string  `json:"member_source"`
					QRImageBase64        *string `json:"qr_image_base64"`
					QRURL                *string `json:"qr_url"`
					QRImageHash          *string `json:"qr_image_hash"`
					QRNote               *string `json:"qr_note"`
					QRExpiresAt          *int64  `json:"qr_expires_at"`
					CleanupOldAsset      *bool   `json:"cleanup_old_asset"`
					LeaseEpoch           *int64  `json:"lease_epoch"`
					LeaseToken           string  `json:"lease_token"`
					AutoCreateClaimToken string  `json:"auto_create_claim_token"`
					AutoCreateGroupName  *string `json:"auto_create_group_name"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				escSlug, rpcErr := validatePathSeg(in.Slug, "短码")
				if rpcErr != nil {
					return nil, rpcErr
				}
				payload := targetSyncInput{
					WorkerID:             in.WorkerID,
					TargetID:             in.TargetID,
					ExternalKey:          in.ExternalKey,
					CreateIfMissing:      in.CreateIfMissing,
					Label:                in.Label,
					Group:                in.Group,
					MemberCount:          in.MemberCount,
					MemberLimit:          in.MemberLimit,
					MemberSource:         in.MemberSource,
					QRImageBase64:        in.QRImageBase64,
					QRURL:                in.QRURL,
					QRImageHash:          in.QRImageHash,
					QRNote:               in.QRNote,
					QRExpiresAt:          in.QRExpiresAt,
					CleanupOldAsset:      in.CleanupOldAsset,
					LeaseEpoch:           in.LeaseEpoch,
					LeaseToken:           in.LeaseToken,
					AutoCreateClaimToken: in.AutoCreateClaimToken,
					AutoCreateGroupName:  in.AutoCreateGroupName,
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/projects/"+escSlug+"/targets/sync", payload)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "set_project_status",
			Description: "启用或停用指定项目。",
			InputSchema: objSchema(map[string]any{
				"slug":       map[string]any{"type": "string", "description": "项目短码"},
				"disabled":   map[string]any{"type": "boolean", "description": "true 为停用，false 为启用"},
				"project_id": map[string]any{"type": "integer", "minimum": 1, "description": "可选，校对 ProjectID"},
				"version":    map[string]any{"type": "integer", "minimum": 1, "description": "可选，校对版本号"},
			}, "slug", "disabled"),
			AnyScopes: anyStatusScopes(),
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Slug      string `json:"slug"`
					Disabled  *bool  `json:"disabled"`
					ProjectID int    `json:"project_id"`
					Version   int    `json:"version"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				if in.Disabled == nil {
					return nil, &rpcError{Code: rpcErrInvalidParams, Message: "请指定 disabled 布尔值"}
				}
				escSlug, rpcErr := validatePathSeg(in.Slug, "短码")
				if rpcErr != nil {
					return nil, rpcErr
				}
				status, body := invokeJSON(c, http.MethodPost, appendRevisionQuery("/api/projects/"+escSlug+"/status", in.ProjectID, in.Version), object{"Disabled": *in.Disabled})
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "reset_project_stats",
			Description: "清零整个项目的访问统计（留空 target）或仅重置单个目标的展示与去重记录。",
			InputSchema: objSchema(map[string]any{
				"slug":       map[string]any{"type": "string", "description": "项目短码"},
				"target":     map[string]any{"type": "string", "description": "目标 ID；留空表示清空整个项目统计"},
				"project_id": map[string]any{"type": "integer", "minimum": 1, "description": "可选，校对 ProjectID"},
				"version":    map[string]any{"type": "integer", "minimum": 1, "description": "可选，校对版本号"},
			}, "slug"),
			AnyScopes: anyResetScopes(),
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Slug      string `json:"slug"`
					Target    string `json:"target"`
					ProjectID int    `json:"project_id"`
					Version   int    `json:"version"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				escSlug, rpcErr := validatePathSeg(in.Slug, "短码")
				if rpcErr != nil {
					return nil, rpcErr
				}
				payload := object{}
				if in.Target != "" {
					payload["Target"] = in.Target
				}
				status, body := invokeJSON(c, http.MethodPost, appendRevisionQuery("/api/projects/"+escSlug+"/reset", in.ProjectID, in.Version), payload)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "delete_project",
			Description: "永久删除指定项目及其所有访问统计和去重记录。",
			InputSchema: objSchema(map[string]any{
				"slug":       map[string]any{"type": "string", "description": "项目短码"},
				"project_id": map[string]any{"type": "integer", "minimum": 1, "description": "可选，校对 ProjectID"},
				"version":    map[string]any{"type": "integer", "minimum": 1, "description": "可选，校对版本号"},
			}, "slug"),
			AnyScopes: anyDeleteScopes(),
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Slug      string `json:"slug"`
					ProjectID int    `json:"project_id"`
					Version   int    `json:"version"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				escSlug, rpcErr := validatePathSeg(in.Slug, "短码")
				if rpcErr != nil {
					return nil, rpcErr
				}
				status, body := invokeJSON(c, http.MethodDelete, appendRevisionQuery("/api/projects/"+escSlug, in.ProjectID, in.Version), nil)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "batch_create_short_links",
			Description: "批量创建 1 至 100 条短网址项目，任一校验失败则整批回滚。",
			InputSchema: objSchema(map[string]any{
				"items": map[string]any{
					"type":     "array",
					"minItems": 1,
					"maxItems": 100,
					"items":    objSchema(projectPropsSchema(true, false, false), "title", "targets"),
				},
			}, "items"),
			AllScopes: []string{"short:create"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Items []mcpProjectInput `json:"items"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				projects := make([]Project, len(in.Items))
				for i, item := range in.Items {
					p := item.toProject()
					p.Kind = "short"
					projects[i] = p
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/batch", projects)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "batch_delete_projects",
			Description: "批量永久删除当前账号名下 1 至 100 个项目。",
			InputSchema: objSchema(map[string]any{
				"slugs": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "maxItems": 100, "description": "项目短码列表"},
			}, "slugs"),
			AnyScopes: anyDeleteScopes(),
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Slugs []string `json:"slugs"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/projects/batch-delete", object{"Slugs": in.Slugs})
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "get_project_qrcode",
			Description: "获取指定项目的分享二维码 PNG 图片（同时返回项目短码与访问 URL）。",
			InputSchema: objSchema(map[string]any{
				"slug":       map[string]any{"type": "string", "description": "项目短码"},
				"project_id": map[string]any{"type": "integer", "minimum": 1, "description": "可选，校对 ProjectID"},
				"version":    map[string]any{"type": "integer", "minimum": 1, "description": "可选，校对版本号"},
			}, "slug"),
			AnyScopes: anyReadScopes(),
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Slug      string `json:"slug"`
					ProjectID int    `json:"project_id"`
					Version   int    `json:"version"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				escSlug, rpcErr := validatePathSeg(in.Slug, "短码")
				if rpcErr != nil {
					return nil, rpcErr
				}
				status, body := invokeJSON(c, http.MethodGet, appendRevisionQuery("/api/projects/"+escSlug, in.ProjectID, in.Version), nil)
				if status >= 400 {
					return mcpAPIResult(status, body), nil
				}
				var details struct {
					Project Project `json:"Project"`
				}
				_ = json.Unmarshal(body, &details)
				qrStatus, _, qrBody := invokeAPI(c.Ctx, c.Internal, http.MethodGet, "/qr/"+escSlug, nil, "", c.Principal.APIKey, c.RemoteAddr, c.XRealIP, c.ToolName)
				if qrStatus >= 400 {
					return mcpAPIResult(qrStatus, qrBody), nil
				}
				meta, _ := json.MarshalIndent(object{
					"Slug":  details.Project.Slug,
					"Title": details.Project.Title,
					"Kind":  details.Project.Kind,
					"URL":   details.Project.URL,
				}, "", "  ")
				return map[string]any{
					"content": []any{
						mcpTextContent(string(meta)),
						map[string]any{
							"type":     "image",
							"data":     base64.StdEncoding.EncodeToString(qrBody),
							"mimeType": "image/png",
						},
					},
					"isError": false,
				}, nil
			},
		},
		{
			Name:        "get_stats",
			Description: "获取访问趋势、今日 24 小时分布及设备/平台/省市/热门项目统计（管理员可通过 scope=all 或 user_id 查看全站或指定成员）。",
			InputSchema: objSchema(map[string]any{
				"days":    map[string]any{"type": "integer", "enum": []int{0, 1, 7, 30}, "description": "统计天数：0 全部、1 今天、7 近 7 天、30 近 30 天"},
				"lite":    map[string]any{"type": "boolean", "description": "为 true 时仅返回 Days 与 Hours"},
				"scope":   map[string]any{"type": "string", "enum": []string{"", "all"}, "description": "管理员传入 all 可查看全站汇总（需 users:read）"},
				"user_id": map[string]any{"type": "integer", "minimum": 1, "description": "管理员查看指定成员统计（需 users:read）"},
			}),
			AnyScopes: anyStatsScopes(),
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Days   *int   `json:"days"`
					Lite   bool   `json:"lite"`
					Scope  string `json:"scope"`
					UserID int    `json:"user_id"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				q := url.Values{}
				if in.Days != nil {
					q.Set("days", strconv.Itoa(*in.Days))
				}
				if in.Lite {
					q.Set("lite", "1")
				}
				if in.Scope != "" {
					q.Set("scope", in.Scope)
				}
				if in.UserID > 0 {
					q.Set("user", strconv.Itoa(in.UserID))
				}
				target := "/api/stats"
				if encoded := q.Encode(); encoded != "" {
					target += "?" + encoded
				}
				status, body := invokeJSON(c, http.MethodGet, target, nil)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "list_visits",
			Description: "分页筛选并查询 IP 访问明细日志（支持按短码、IP、设备、平台、省市与成员范围筛选）。",
			InputSchema: objSchema(map[string]any{
				"days":     map[string]any{"type": "integer", "enum": []int{0, 1, 7, 30}, "description": "时间范围（0 全部、1 今天、7 近 7 天、30 近 30 天）"},
				"slug":     map[string]any{"type": "string", "description": "按项目短码精确筛选"},
				"ip":       map[string]any{"type": "string", "description": "按 IP 子串筛选"},
				"device":   map[string]any{"type": "string", "description": "按设备类型筛选（iOS/Android/Windows/Mac/Linux/Other）"},
				"app":      map[string]any{"type": "string", "description": "按访问平台筛选（wechat/douyin/Chrome 等）"},
				"province": map[string]any{"type": "string", "description": "按省份或城市关键字筛选"},
				"page":     map[string]any{"type": "integer", "minimum": 1, "description": "页码，默认 1"},
				"limit":    map[string]any{"type": "integer", "minimum": 1, "maximum": 100, "description": "每页条数（1-100），默认 30"},
				"scope":    map[string]any{"type": "string", "enum": []string{"", "all"}, "description": "管理员传入 all 查看全站日志（需 users:read）"},
				"user_id":  map[string]any{"type": "integer", "minimum": 1, "description": "管理员查看指定成员日志（需 users:read）"},
			}),
			AnyScopes: anyReadScopes(),
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Days     *int   `json:"days"`
					Slug     string `json:"slug"`
					IP       string `json:"ip"`
					Device   string `json:"device"`
					App      string `json:"app"`
					Province string `json:"province"`
					Page     int    `json:"page"`
					Limit    int    `json:"limit"`
					Scope    string `json:"scope"`
					UserID   int    `json:"user_id"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				q := url.Values{}
				if in.Days != nil {
					q.Set("days", strconv.Itoa(*in.Days))
				}
				if in.Slug != "" {
					q.Set("slug", in.Slug)
				}
				if in.IP != "" {
					q.Set("ip", in.IP)
				}
				if in.Device != "" {
					q.Set("device", in.Device)
				}
				if in.App != "" {
					q.Set("app", in.App)
				}
				if in.Province != "" {
					q.Set("province", in.Province)
				}
				if in.Page > 0 {
					q.Set("page", strconv.Itoa(in.Page))
				}
				if in.Limit > 0 {
					q.Set("limit", strconv.Itoa(in.Limit))
				}
				if in.Scope != "" {
					q.Set("scope", in.Scope)
				}
				if in.UserID > 0 {
					q.Set("user", strconv.Itoa(in.UserID))
				}
				target := "/api/visits"
				if encoded := q.Encode(); encoded != "" {
					target += "?" + encoded
				}
				status, body := invokeJSON(c, http.MethodGet, target, nil)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "list_assets",
			Description: "列出当前账号素材库中的所有图片素材。",
			InputSchema: objSchema(map[string]any{}),
			AllScopes:   []string{"assets:read"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct{}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodGet, "/api/assets", nil)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "upload_asset",
			Description: "向当前账号素材库上传一张 JPG、PNG 或 GIF 图片（最大 5 MB）。",
			InputSchema: objSchema(map[string]any{
				"filename":       map[string]any{"type": "string", "description": "文件名，需包含 .jpg/.jpeg/.png/.gif 扩展名"},
				"content_base64": map[string]any{"type": "string", "description": "图片二进制内容的 Base64 编码"},
			}, "filename", "content_base64"),
			AllScopes: []string{"assets:upload"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Filename      string `json:"filename"`
					ContentBase64 string `json:"content_base64"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				name := filepath.Base(strings.TrimSpace(in.Filename))
				if name == "" || name == "." || name == "/" {
					return nil, &rpcError{Code: rpcErrInvalidParams, Message: "文件名无效"}
				}
				rawBytes, err := base64.StdEncoding.DecodeString(strings.TrimSpace(in.ContentBase64))
				if err != nil {
					return nil, &rpcError{Code: rpcErrInvalidParams, Message: "content_base64 不是有效的 Base64 编码"}
				}
				var buf bytes.Buffer
				mw := multipart.NewWriter(&buf)
				part, err := mw.CreateFormFile("image", name)
				if err != nil {
					return nil, &rpcError{Code: rpcErrInternal, Message: "构造上传表单失败"}
				}
				_, _ = part.Write(rawBytes)
				_ = mw.Close()
				status, _, body := invokeAPI(c.Ctx, c.Internal, http.MethodPost, "/api/assets", buf.Bytes(), mw.FormDataContentType(), c.Principal.APIKey, c.RemoteAddr, c.XRealIP, c.ToolName)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "delete_asset",
			Description: "删除指定 ID 的素材图片（若仍被项目引用会拒绝删除）。",
			InputSchema: objSchema(map[string]any{
				"id": map[string]any{"type": "string", "description": "素材 ID"},
			}, "id"),
			AllScopes: []string{"assets:delete"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					ID string `json:"id"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				escID, rpcErr := validatePathSeg(in.ID, "素材编号")
				if rpcErr != nil {
					return nil, rpcErr
				}
				status, body := invokeJSON(c, http.MethodDelete, "/api/assets/"+escID, nil)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "batch_delete_assets",
			Description: "批量删除 1 至 100 张未被引用的素材图片。",
			InputSchema: objSchema(map[string]any{
				"ids": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "maxItems": 100, "description": "素材 ID 列表"},
			}, "ids"),
			AllScopes: []string{"assets:delete"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					IDs []string `json:"ids"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/assets/batch-delete", object{"IDs": in.IDs})
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "list_api_keys",
			Description: "列出当前密钥签发的直接子密钥（不含明文 Token）。",
			InputSchema: objSchema(map[string]any{}),
			AllScopes:   []string{"keys:read"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct{}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodGet, "/api/keys", nil)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "create_api_key",
			Description: "创建受限委派的子 API 密钥（只能委派当前密钥已拥有的非 keys:* 权限，返回一次性 Token）。",
			InputSchema: objSchema(map[string]any{
				"name":    map[string]any{"type": "string", "description": "密钥名称"},
				"scopes":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "description": "权限列表"},
				"quota":   map[string]any{"type": "integer", "minimum": 0, "description": "请求额度（0 表示不限）"},
				"ip":      map[string]any{"type": "string", "description": "限定调用 IP（留空不限）"},
				"expires": map[string]any{"type": "integer", "minimum": 0, "description": "到期时间戳（Unix 秒，0 表示长期有效）"},
			}, "name", "scopes"),
			AllScopes: []string{"keys:create"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Name    string   `json:"name"`
					Scopes  []string `json:"scopes"`
					Quota   int      `json:"quota"`
					IP      string   `json:"ip"`
					Expires int64    `json:"expires"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/keys", Key{
					Name:    in.Name,
					Scopes:  ScopeList(in.Scopes),
					Quota:   in.Quota,
					IP:      in.IP,
					Expires: in.Expires,
				})
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "update_api_key",
			Description: "更新直接子密钥的名称、额度、IP 限制、到期时间与权限范围（保存后会撤销其下级子密钥）。",
			InputSchema: objSchema(map[string]any{
				"id":      map[string]any{"type": "string", "description": "子密钥 ID（16 位前缀）"},
				"name":    map[string]any{"type": "string", "description": "密钥名称"},
				"scopes":  map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "description": "权限列表"},
				"quota":   map[string]any{"type": "integer", "minimum": 0, "description": "请求额度（0 表示不限）"},
				"ip":      map[string]any{"type": "string", "description": "限定调用 IP（留空不限）"},
				"expires": map[string]any{"type": "integer", "minimum": 0, "description": "到期时间戳（Unix 秒，0 表示长期有效）"},
			}, "id", "name", "scopes"),
			AllScopes: []string{"keys:update"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					ID      string   `json:"id"`
					Name    string   `json:"name"`
					Scopes  []string `json:"scopes"`
					Quota   int      `json:"quota"`
					IP      string   `json:"ip"`
					Expires int64    `json:"expires"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodPut, "/api/keys", Key{
					ID:      in.ID,
					Name:    in.Name,
					Scopes:  ScopeList(in.Scopes),
					Quota:   in.Quota,
					IP:      in.IP,
					Expires: in.Expires,
				})
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "revoke_api_key",
			Description: "立即撤销指定的直接子密钥及其级联签发的下级密钥。",
			InputSchema: objSchema(map[string]any{
				"id": map[string]any{"type": "string", "description": "要撤销的子密钥 ID（16 位前缀）"},
			}, "id"),
			AllScopes: []string{"keys:revoke"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					ID string `json:"id"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				if strings.TrimSpace(in.ID) == "" {
					return nil, &rpcError{Code: rpcErrInvalidParams, Message: "缺少密钥 ID"}
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/keys", object{"ID": in.ID})
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "list_audit_logs",
			Description: "获取当前账号最近 100 条成功的 API / MCP 调用及密钥变更审计记录。",
			InputSchema: objSchema(map[string]any{}),
			AllScopes:   []string{"keys:audit"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct{}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodGet, "/api/audit", nil)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "get_admin_overview",
			Description: "管理员获取团队成员列表、成员统计汇总（UserStats）与用户组列表。",
			InputSchema: objSchema(map[string]any{}),
			AdminOnly:   true,
			AnyScopes:   []string{"users:read", "groups:read"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct{}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodGet, "/api/manage", nil)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "inspect_user",
			Description: "管理员查看指定成员的名下项目、统计数据、素材数量及最近访问日志（受当前密钥项目权限过滤）。",
			InputSchema: objSchema(map[string]any{
				"user_id": map[string]any{"type": "integer", "minimum": 1, "description": "成员用户 ID"},
			}, "user_id"),
			AdminOnly: true,
			AllScopes: []string{"users:read"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					UserID int `json:"user_id"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				if in.UserID <= 0 {
					return nil, &rpcError{Code: rpcErrInvalidParams, Message: "成员编号无效"}
				}
				status, body := invokeJSON(c, http.MethodGet, "/api/manage/user/"+strconv.Itoa(in.UserID), nil)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "save_user",
			Description: "管理员创建（id=0 或省略）或修改（id>0）普通成员账号；修改成员会撤销其已有会话和密钥。",
			InputSchema: objSchema(map[string]any{
				"id":       map[string]any{"type": "integer", "minimum": 0, "description": "成员 ID（0 或省略表示创建，大于 0 表示修改）"},
				"name":     map[string]any{"type": "string", "description": "账号名（创建时必填）"},
				"email":    map[string]any{"type": "string", "description": "邮箱地址"},
				"password": map[string]any{"type": "string", "description": "密码（创建时必填；修改时留空保持不变）"},
				"team":     map[string]any{"type": "integer", "minimum": 1, "description": "所属用户组 ID，默认 1"},
				"disabled": map[string]any{"type": "boolean", "description": "是否停用账号"},
				"expires":  map[string]any{"type": "integer", "minimum": 0, "description": "到期时间戳（Unix 秒，0 表示长期有效）"},
			}, "email"),
			AdminOnly: true,
			AnyScopes: []string{"users:create", "users:update"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					ID       int    `json:"id"`
					Name     string `json:"name"`
					Email    string `json:"email"`
					Password string `json:"password"`
					Team     int    `json:"team"`
					Disabled bool   `json:"disabled"`
					Expires  int64  `json:"expires"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				if in.Team == 0 {
					in.Team = 1
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/manage/user", object{
					"User": User{
						ID:       in.ID,
						Name:     in.Name,
						Email:    in.Email,
						Team:     in.Team,
						Disabled: in.Disabled,
						Expires:  in.Expires,
					},
					"Password": in.Password,
				})
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "delete_user",
			Description: "管理员永久删除指定非管理员成员及其名下项目、素材和密钥。",
			InputSchema: objSchema(map[string]any{
				"user_id": map[string]any{"type": "integer", "minimum": 1, "description": "成员用户 ID"},
			}, "user_id"),
			AdminOnly: true,
			AllScopes: []string{"users:delete"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					UserID int `json:"user_id"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				if in.UserID <= 0 {
					return nil, &rpcError{Code: rpcErrInvalidParams, Message: "成员编号无效"}
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/manage/delete-user", object{"User": User{ID: in.UserID}})
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "batch_delete_users",
			Description: "管理员批量删除 1 至 100 位非管理员成员。",
			InputSchema: objSchema(map[string]any{
				"ids": map[string]any{"type": "array", "items": map[string]any{"type": "integer", "minimum": 1}, "minItems": 1, "maxItems": 100, "description": "成员 ID 列表"},
			}, "ids"),
			AdminOnly: true,
			AllScopes: []string{"users:delete"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					IDs []int `json:"ids"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/manage/users/batch-delete", object{"IDs": in.IDs})
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "admin_batch_delete_projects",
			Description: "管理员跨成员批量永久删除 1 至 100 个项目（需同时具备 users:delete 与对应项目模块的 delete 权限）。",
			InputSchema: objSchema(map[string]any{
				"slugs": map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "minItems": 1, "maxItems": 100, "description": "项目短码列表"},
			}, "slugs"),
			AdminOnly: true,
			AllScopes: []string{"users:delete"},
			AnyScopes: anyDeleteScopes(),
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Slugs []string `json:"slugs"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/manage/projects/batch-delete", object{"Slugs": in.Slugs})
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "save_team",
			Description: "管理员创建（id=0 或省略）或修改（id>0）用户组及限额、模块权限和域名授权。",
			InputSchema: objSchema(map[string]any{
				"id":         map[string]any{"type": "integer", "minimum": 0, "description": "用户组 ID（0 或省略表示创建）"},
				"name":       map[string]any{"type": "string", "description": "用户组名称"},
				"modules":    map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": []string{"group", "service", "channel", "short", "assets", "api"}}, "description": "允许使用的模块列表"},
				"quota":      map[string]any{"type": "integer", "minimum": 0, "description": "群活码创建上限（0 不限）"},
				"link_quota": map[string]any{"type": "integer", "minimum": 0, "description": "项目创建总数上限（0 不限，含所有模块）"},
				"max_visits": map[string]any{"type": "integer", "minimum": 0, "description": "单项目最大访问次数（0 不限，含所有模块）"},
				"domains":    map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "限定可用域名列表（不传表示不限制）"},
			}, "name"),
			AdminOnly: true,
			AnyScopes: []string{"groups:create", "groups:update"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					ID        int       `json:"id"`
					Name      string    `json:"name"`
					Modules   []string  `json:"modules"`
					Quota     int       `json:"quota"`
					LinkQuota int       `json:"link_quota"`
					MaxVisits int       `json:"max_visits"`
					Domains   *[]string `json:"domains"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				var domains []string
				if in.Domains != nil {
					domains = *in.Domains
					if domains == nil {
						domains = []string{}
					}
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/manage/team", object{
					"Team": Team{
						ID:        in.ID,
						Name:      in.Name,
						Modules:   strings.Join(in.Modules, ","),
						Quota:     in.Quota,
						LinkQuota: in.LinkQuota,
						MaxVisits: in.MaxVisits,
						Domains:   domains,
					},
				})
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "delete_team",
			Description: "管理员删除空的非默认用户组。",
			InputSchema: objSchema(map[string]any{
				"team_id": map[string]any{"type": "integer", "minimum": 2, "description": "用户组 ID（不可为默认组 1）"},
			}, "team_id"),
			AdminOnly: true,
			AllScopes: []string{"groups:delete"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					TeamID int `json:"team_id"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				if in.TeamID <= 0 {
					return nil, &rpcError{Code: rpcErrInvalidParams, Message: "用户组编号无效"}
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/manage/delete-team", object{"Team": Team{ID: in.TeamID}})
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "get_settings",
			Description: "管理员获取系统配置（可选域名列表、图片域名 ImageBase、是否开放注册 AllowRegister 及用户组域名授权）。",
			InputSchema: objSchema(map[string]any{}),
			AdminOnly:   true,
			AllScopes:   []string{"settings:read"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct{}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodGet, "/api/settings", nil)
				return mcpAPIResult(status, body), nil
			},
		},
		{
			Name:        "update_settings",
			Description: "管理员更新系统配置（域名列表、图片域名、是否允许自助注册）。",
			InputSchema: objSchema(map[string]any{
				"domains":        map[string]any{"type": "array", "items": map[string]any{"type": "string"}, "description": "可选域名列表（含协议、无路径）"},
				"image_base":     map[string]any{"type": "string", "description": "素材图片独立域名（含协议、无路径，留空使用主域名）"},
				"allow_register": map[string]any{"type": "boolean", "description": "是否允许自助注册"},
			}),
			AdminOnly: true,
			AllScopes: []string{"settings:write"},
			Run: func(c mcpCallContext, raw json.RawMessage) (any, *rpcError) {
				var in struct {
					Domains       []string `json:"domains"`
					ImageBase     string   `json:"image_base"`
					AllowRegister bool     `json:"allow_register"`
				}
				if err := decodeToolArgs(raw, &in); err != nil {
					return nil, err
				}
				status, body := invokeJSON(c, http.MethodPost, "/api/manage/settings", object{
					"Settings": Settings{
						Domains:       in.Domains,
						ImageBase:     in.ImageBase,
						AllowRegister: in.AllowRegister,
					},
				})
				return mcpAPIResult(status, body), nil
			},
		},
	}
}
