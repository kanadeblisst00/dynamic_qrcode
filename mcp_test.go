package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"image"
	"image/png"
	"net/http"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
)

func TestMCPHTTPProtocolGuards(t *testing.T) {
	h := (&app{}).routes()

	for _, tc := range []struct {
		method    string
		auth      string
		wantCode  int
		wantAllow string
		wantAuth  string
	}{
		{http.MethodGet, "", http.StatusMethodNotAllowed, "POST, DELETE", ""},
		{http.MethodPut, "", http.StatusMethodNotAllowed, "", ""},
		{http.MethodDelete, "", http.StatusNoContent, "", ""},
		{http.MethodPost, "", http.StatusUnauthorized, "", "Bearer"},
		{http.MethodPost, "Basic dXNlcjpwYXNz", http.StatusUnauthorized, "", "Bearer"},
	} {
		req := httptest.NewRequest(tc.method, testBase+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":1,"method":"ping"}`))
		if tc.auth != "" {
			req.Header.Set("Authorization", tc.auth)
		}
		w := httptest.NewRecorder()
		h.ServeHTTP(w, req)
		if w.Code != tc.wantCode {
			t.Fatalf("%s /mcp (auth=%q) = %d, want %d (%s)", tc.method, tc.auth, w.Code, tc.wantCode, w.Body.String())
		}
		if tc.wantAllow != "" && w.Header().Get("Allow") != tc.wantAllow {
			t.Fatalf("%s /mcp Allow = %q, want %q", tc.method, w.Header().Get("Allow"), tc.wantAllow)
		}
		if tc.wantAuth != "" && !strings.Contains(w.Header().Get("WWW-Authenticate"), tc.wantAuth) {
			t.Fatalf("%s /mcp WWW-Authenticate = %q, want %q", tc.method, w.Header().Get("WWW-Authenticate"), tc.wantAuth)
		}
	}
}

func TestMCPToolCatalogAndFiltering(t *testing.T) {
	if len(mcpTools) != 33 {
		t.Fatalf("expected 33 MCP tools, got %d", len(mcpTools))
	}
	seen := make(map[string]bool, len(mcpTools))
	for _, tool := range mcpTools {
		if tool.Name == "" || seen[tool.Name] {
			t.Fatalf("duplicate or empty tool name: %q", tool.Name)
		}
		seen[tool.Name] = true
		if strings.TrimSpace(tool.Description) == "" {
			t.Fatalf("tool %s missing description", tool.Name)
		}
		if tool.InputSchema["type"] != "object" {
			t.Fatalf("tool %s inputSchema type = %v, want object", tool.Name, tool.InputSchema["type"])
		}
		if addProps, ok := tool.InputSchema["additionalProperties"].(bool); !ok || addProps {
			t.Fatalf("tool %s inputSchema additionalProperties must be false", tool.Name)
		}
		props, ok := tool.InputSchema["properties"].(map[string]any)
		if !ok {
			t.Fatalf("tool %s missing properties map", tool.Name)
		}
		if reqs, ok := tool.InputSchema["required"].([]string); ok {
			for _, r := range reqs {
				if _, exists := props[r]; !exists {
					t.Fatalf("tool %s required field %q missing in properties", tool.Name, r)
				}
			}
		}
	}

	toolNames := func(p mcpPrincipal) []string {
		list := filterMCPTools(p)
		out := make([]string, len(list))
		for i, item := range list {
			out[i] = item["name"].(string)
		}
		return out
	}

	// Member read-only key
	readOnly := toolNames(mcpPrincipal{User: User{Modules: "short,api"}, Scopes: []string{"short:read"}})
	wantReadOnly := []string{"list_projects", "get_project", "get_project_qrcode", "list_visits"}
	if !slices.Equal(readOnly, wantReadOnly) {
		t.Fatalf("readOnly tools = %v, want %v", readOnly, wantReadOnly)
	}

	// Asset-only key
	assetsOnly := toolNames(mcpPrincipal{User: User{Modules: "assets,api"}, Scopes: []string{"assets:read", "assets:upload", "assets:delete"}})
	wantAssets := []string{"list_assets", "upload_asset", "delete_asset", "batch_delete_assets"}
	if !slices.Equal(assetsOnly, wantAssets) {
		t.Fatalf("assets tools = %v, want %v", assetsOnly, wantAssets)
	}

	// Delegated key
	delegated := toolNames(mcpPrincipal{User: User{Modules: "short,api"}, Scopes: []string{"keys:read", "keys:create", "short:read"}})
	for _, want := range []string{"list_projects", "get_project", "list_api_keys", "create_api_key"} {
		if !slices.Contains(delegated, want) {
			t.Fatalf("delegated missing %s: %v", want, delegated)
		}
	}
	if slices.Contains(delegated, "get_admin_overview") {
		t.Fatalf("non-admin delegated key exposed admin tool")
	}

	// Non-admin with spoofed admin scopes gets zero admin tools
	spoofed := toolNames(mcpPrincipal{User: User{Admin: false, Modules: "api"}, Scopes: []string{"users:read", "settings:write", "groups:delete"}})
	if len(spoofed) != 0 {
		t.Fatalf("spoofed non-admin got tools: %v", spoofed)
	}

	// Admin with full grants gets all 33 tools
	adminUser := User{Admin: true}
	allAdmin := toolNames(mcpPrincipal{User: adminUser, Scopes: adminUser.grants()})
	if len(allAdmin) != len(mcpTools) {
		t.Fatalf("admin got %d tools, want %d", len(allAdmin), len(mcpTools))
	}
}

func TestMCPJSONRPCDispatchUnit(t *testing.T) {
	principal := mcpPrincipal{
		User:   User{ID: 1, Admin: true, Modules: "short,api"},
		Scopes: []string{"short:read"},
		APIKey: "unit-test-key",
	}
	dummyInternal := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		_, _ = w.Write([]byte(`[]`))
	})

	// Protocol version negotiation
	for _, tc := range []struct {
		reqVer  string
		wantVer string
	}{
		{"2025-06-18", "2025-06-18"},
		{"2025-03-26", "2025-03-26"},
		{"2024-11-05", "2024-11-05"},
		{"2099-01-01", "2025-03-26"},
	} {
		payload, _ := json.Marshal(map[string]any{
			"jsonrpc": "2.0",
			"id":      1,
			"method":  "initialize",
			"params":  map[string]any{"protocolVersion": tc.reqVer},
		})
		respBytes, ok := handleMCPMessage(context.Background(), dummyInternal, principal, "127.0.0.1:0", "", payload)
		if !ok {
			t.Fatalf("initialize expected response body")
		}
		var resp struct {
			Result struct {
				ProtocolVersion string `json:"protocolVersion"`
				ServerInfo      struct {
					Name string `json:"name"`
				} `json:"serverInfo"`
			} `json:"result"`
		}
		if err := json.Unmarshal(respBytes, &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Result.ProtocolVersion != tc.wantVer || resp.Result.ServerInfo.Name != mcpServerName {
			t.Fatalf("negotiated (%q, %q), want (%q, %q)", resp.Result.ProtocolVersion, resp.Result.ServerInfo.Name, tc.wantVer, mcpServerName)
		}
	}

	// Notification produces no response
	if _, ok := handleMCPMessage(context.Background(), dummyInternal, principal, "", "", []byte(`{"jsonrpc":"2.0","method":"notifications/initialized"}`)); ok {
		t.Fatal("notification should not produce a response")
	}

	// Standard JSON-RPC errors
	for _, tc := range []struct {
		name     string
		payload  string
		wantCode int
	}{
		{"parse error", `{bad json`, rpcErrParse},
		{"invalid version", `{"jsonrpc":"1.0","id":1,"method":"ping"}`, rpcErrInvalidRequest},
		{"unknown method", `{"jsonrpc":"2.0","id":2,"method":"resources/list"}`, rpcErrMethodNotFound},
		{"unknown tool", `{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"missing_tool"}}`, rpcErrInvalidParams},
	} {
		respBytes, ok := handleMCPMessage(context.Background(), dummyInternal, principal, "", "", []byte(tc.payload))
		if !ok {
			t.Fatalf("%s expected error response", tc.name)
		}
		var resp rpcResponse
		if err := json.Unmarshal(respBytes, &resp); err != nil {
			t.Fatal(err)
		}
		if resp.Error == nil || resp.Error.Code != tc.wantCode {
			t.Fatalf("%s error = %+v, want code %d", tc.name, resp.Error, tc.wantCode)
		}
	}

	// Batch request (notification + ping + tools/list)
	batch := `[
		{"jsonrpc":"2.0","method":"notifications/initialized"},
		{"jsonrpc":"2.0","id":10,"method":"ping"},
		{"jsonrpc":"2.0","id":11,"method":"tools/list"}
	]`
	batchRespBytes, ok := handleMCPMessage(context.Background(), dummyInternal, principal, "", "", []byte(batch))
	if !ok {
		t.Fatal("batch expected response")
	}
	var batchResp []rpcResponse
	if err := json.Unmarshal(batchRespBytes, &batchResp); err != nil {
		t.Fatal(err)
	}
	if len(batchResp) != 2 {
		t.Fatalf("expected 2 batch responses, got %d", len(batchResp))
	}

	// Stdio framing without DB returns JSON-RPC error cleanly without panicking
	var out bytes.Buffer
	err := (&app{}).serveMCPStdio(context.Background(), strings.NewReader("{\"jsonrpc\":\"2.0\",\"id\":9,\"method\":\"ping\"}\n"), &out, "invalid-key", dummyInternal)
	if err != nil {
		t.Fatalf("serveMCPStdio returned error: %v", err)
	}
	var stdioResp rpcResponse
	if err := json.Unmarshal(bytes.TrimSpace(out.Bytes()), &stdioResp); err != nil {
		t.Fatal(err)
	}
	if stdioResp.Error == nil || stdioResp.Error.Code != rpcErrInvalidRequest {
		t.Fatalf("unexpected stdio unauthorized response: %+v", stdioResp)
	}
}

func TestMCPAuthQueryColumns(t *testing.T) {
	lower := strings.ToLower(mcpAuthQuery)
	if !strings.Contains(lower, "t.scopes") || !strings.Contains(lower, "t.parent_hash") {
		t.Fatalf("mcpAuthQuery missing token scope/parent columns: %s", mcpAuthQuery)
	}
	selectPart := strings.SplitN(lower, "from users", 2)[0]
	// Count top-level columns by counting commas outside parentheses
	depth, cols := 0, 1
	for _, r := range selectPart {
		switch r {
		case '(':
			depth++
		case ')':
			depth--
		case ',':
			if depth == 0 {
				cols++
			}
		}
	}
	if cols != 13 {
		t.Fatalf("mcpAuthQuery expected 13 selected columns matching Scan, got %d", cols)
	}
}

func TestOpenAPIConsistencyFixes(t *testing.T) {
	f := setup(t)
	m := f.member("alice")
	shortProj := m.create(sample("short"))
	groupProj := m.create(sample("group"))
	f.call("GET", "/s/"+shortProj.Slug, nil, 302)
	f.call("GET", "/s/"+groupProj.Slug, nil, 200)

	// Determine member ID
	mg := parsed[struct{ Users []User }](t, f.call("GET", "/api/manage", nil, 200))
	var memberID int
	for _, u := range mg.Users {
		if u.Name == "alice" {
			memberID = u.ID
		}
	}

	// 1. inspectUser respects <kind>:read and <kind>:stats for API keys
	inspectKey := f.scoped("users:read", "short:read", "short:stats")
	inspected := parsed[struct {
		Projects []Project
		Visits   []VisitLog
		Stats    struct {
			Summary map[string]int
		}
	}](t, inspectKey.call("GET", "/api/manage/user/"+strconv.Itoa(memberID), nil, 200))
	if len(inspected.Projects) != 1 || inspected.Projects[0].Kind != "short" {
		t.Fatalf("inspectUser leaked unauthorized projects: %+v", inspected.Projects)
	}
	if len(inspected.Visits) != 1 || inspected.Visits[0].Kind != "short" {
		t.Fatalf("inspectUser leaked unauthorized visits: %+v", inspected.Visits)
	}
	if inspected.Stats.Summary["TotalHits"] != 1 || inspected.Stats.Summary["TotalProjects"] != 1 {
		t.Fatalf("inspectUser leaked unauthorized stats: %+v", inspected.Stats.Summary)
	}

	// 2. adminBatchDeleteProjects enforces <kind>:delete and existence
	delKey := f.scoped("users:delete", "short:delete")
	delKey.call("POST", "/api/manage/projects/batch-delete", object{"Slugs": []string{"nonexistent-slug"}}, 400)
	delKey.call("POST", "/api/manage/projects/batch-delete", object{"Slugs": []string{groupProj.Slug}}, 403)
	delKey.call("POST", "/api/manage/projects/batch-delete", object{"Slugs": []string{shortProj.Slug}}, 200)

	// 3. POST /api/projects returns 400 for removed/invalid kinds even for API keys
	creatorKey := f.scoped("short:create")
	creatorKey.call("POST", "/api/projects", sample("shop"), 400)
	creatorKey.call("POST", "/api/projects", sample("group"), 403)

	// 4. POST /api/batch enforces short:create upfront
	readKey := f.scoped("short:read")
	readKey.call("POST", "/api/batch", []Project{}, 403)

	// 5. details() and action() check scope (403) before revision (409)
	mine := f.create(sample("short"))
	noPerm := f.scoped("group:read")
	noPerm.call("GET", "/api/projects/"+mine.Slug+"?version=999", nil, 403)
	noPerm.call("POST", "/api/projects/"+mine.Slug+"/status?version=999", object{"Disabled": true}, 403)
	noPerm.call("POST", "/api/projects/"+mine.Slug+"/unknown?version=999", object{}, 404)

	// 6. stats rejects scope=all combined with user
	f.call("GET", "/api/stats?scope=all&user=1", nil, 400)

	// 7. visits enforces <kind>:read and users:read for scope=all / user
	noAdminRead := f.scoped("short:read")
	noAdminRead.call("GET", "/api/visits?scope=all", nil, 403)
	f.scoped("short:stats").call("GET", "/api/visits", nil, 403)

	// 8. account returns non-null Domains array and effective Scopes
	accBody := f.call("GET", "/api/account", nil, 200).Body.String()
	if strings.Contains(accBody, `"Domains":null`) {
		t.Fatalf("expected non-null Domains array in /api/account: %s", accBody)
	}
	var acc struct {
		Domains []string
		Scopes  []string
	}
	if err := json.Unmarshal([]byte(accBody), &acc); err != nil {
		t.Fatal(err)
	}
	if acc.Domains == nil || len(acc.Scopes) == 0 {
		t.Fatalf("unexpected /api/account response: %+v", acc)
	}
}

func mcpPost(t *testing.T, h http.Handler, key string, body any) *httptest.ResponseRecorder {
	t.Helper()
	b, err := json.Marshal(body)
	if err != nil {
		t.Fatal(err)
	}
	req := httptest.NewRequest(http.MethodPost, testBase+"/mcp", bytes.NewReader(b))
	req.RemoteAddr = "127.0.0.1:41000"
	req.Header.Set("Content-Type", "application/json")
	if key != "" {
		req.Header.Set("Authorization", "Bearer "+key)
	}
	w := httptest.NewRecorder()
	h.ServeHTTP(w, req)
	return w
}

func mcpToolCall(t *testing.T, h http.Handler, key string, id int, tool string, args any) (bool, []map[string]any) {
	t.Helper()
	w := mcpPost(t, h, key, map[string]any{
		"jsonrpc": "2.0",
		"id":      id,
		"method":  "tools/call",
		"params": map[string]any{
			"name":      tool,
			"arguments": args,
		},
	})
	if w.Code != http.StatusOK {
		t.Fatalf("MCP %s HTTP %d: %s", tool, w.Code, w.Body.String())
	}
	var resp struct {
		Error  *rpcError `json:"error"`
		Result struct {
			IsError bool             `json:"isError"`
			Content []map[string]any `json:"content"`
		} `json:"result"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &resp); err != nil {
		t.Fatal(err)
	}
	if resp.Error != nil {
		t.Fatalf("MCP %s JSON-RPC error: %+v", tool, resp.Error)
	}
	return resp.Result.IsError, resp.Result.Content
}

func TestMCPStreamableHTTPEndToEnd(t *testing.T) {
	f := setup(t)
	h := f.handler

	keyRes := parsed[map[string]string](t, f.call("POST", "/api/keys", Key{
		Name:   "mcp-e2e",
		Quota:  25,
		IP:     "127.0.0.1",
		Scopes: []string{"short:read", "short:create", "short:update", "short:status", "short:reset", "short:delete", "short:stats", "assets:read", "assets:upload", "assets:delete", "keys:audit"},
	}, 200))
	apiKey := keyRes["Token"]
	keyID := keyRes["ID"]

	// 1. initialize & notifications/initialized & ping & tools/list do not consume quota
	initW := mcpPost(t, h, apiKey, map[string]any{
		"jsonrpc": "2.0",
		"id":      1,
		"method":  "initialize",
		"params":  map[string]any{"protocolVersion": "2025-06-18"},
	})
	if initW.Code != http.StatusOK || !strings.Contains(initW.Body.String(), `"2025-06-18"`) {
		t.Fatalf("initialize failed: %d %s", initW.Code, initW.Body.String())
	}
	notifW := mcpPost(t, h, apiKey, map[string]any{"jsonrpc": "2.0", "method": "notifications/initialized"})
	if notifW.Code != http.StatusAccepted {
		t.Fatalf("notification status = %d, want 202", notifW.Code)
	}
	if pingW := mcpPost(t, h, apiKey, map[string]any{"jsonrpc": "2.0", "id": 2, "method": "ping"}); pingW.Code != http.StatusOK {
		t.Fatalf("ping failed: %d", pingW.Code)
	}
	listW := mcpPost(t, h, apiKey, map[string]any{"jsonrpc": "2.0", "id": 3, "method": "tools/list"})
	if listW.Code != http.StatusOK {
		t.Fatalf("tools/list failed: %d", listW.Code)
	}
	var toolsList struct {
		Result struct {
			Tools []struct {
				Name string `json:"name"`
			} `json:"tools"`
		} `json:"result"`
	}
	if err := json.Unmarshal(listW.Body.Bytes(), &toolsList); err != nil {
		t.Fatal(err)
	}
	if len(toolsList.Result.Tools) == 0 {
		t.Fatal("expected non-empty tools list")
	}
	for _, item := range toolsList.Result.Tools {
		if item.Name == "get_admin_overview" || item.Name == "create_api_key" {
			t.Fatalf("unexpected unauthorized tool in list: %s", item.Name)
		}
	}
	// Verify quota is still 0 after handshake and tools/list
	for _, k := range parsed[[]Key](t, f.call("GET", "/api/keys", nil, 200)) {
		if k.ID == keyID && k.Used != 0 {
			t.Fatalf("handshake/list consumed quota: used=%d", k.Used)
		}
	}

	// 2. Project CRUD + QR code via MCP
	isErr, content := mcpToolCall(t, h, apiKey, 4, "create_project", map[string]any{
		"kind":  "short",
		"title": "MCP 短链",
		"targets": []map[string]any{
			{"url": "https://example.org/mcp-1"},
		},
	})
	if isErr {
		t.Fatalf("create_project failed: %+v", content)
	}
	var created Project
	if err := json.Unmarshal([]byte(content[0]["text"].(string)), &created); err != nil {
		t.Fatal(err)
	}

	isErr, content = mcpToolCall(t, h, apiKey, 5, "list_projects", map[string]any{"kind": "short", "query": "MCP"})
	if isErr || !strings.Contains(content[0]["text"].(string), created.Slug) {
		t.Fatalf("list_projects failed: %v %+v", isErr, content)
	}

	// Generate a hit and check stats & visits
	f.call("GET", "/s/"+created.Slug, nil, 302)

	isErr, content = mcpToolCall(t, h, apiKey, 6, "get_project", map[string]any{"slug": created.Slug})
	if isErr || !strings.Contains(content[0]["text"].(string), `"Hits": 1`) {
		t.Fatalf("get_project failed: %v %+v", isErr, content)
	}

	isErr, content = mcpToolCall(t, h, apiKey, 7, "update_project", map[string]any{
		"slug":       created.Slug,
		"kind":       "short",
		"title":      "MCP 短链新版",
		"version":    created.Version,
		"project_id": created.ProjectID,
		"targets": []map[string]any{
			{"id": created.Targets[0].ID, "url": "https://example.org/mcp-2"},
		},
	})
	if isErr || !strings.Contains(content[0]["text"].(string), "MCP 短链新版") {
		t.Fatalf("update_project failed: %v %+v", isErr, content)
	}

	isErr, content = mcpToolCall(t, h, apiKey, 8, "set_project_status", map[string]any{"slug": created.Slug, "disabled": true})
	if isErr {
		t.Fatalf("set_project_status failed: %+v", content)
	}
	isErr, content = mcpToolCall(t, h, apiKey, 9, "reset_project_stats", map[string]any{"slug": created.Slug})
	if isErr {
		t.Fatalf("reset_project_stats failed: %+v", content)
	}
	isErr, content = mcpToolCall(t, h, apiKey, 10, "get_project_qrcode", map[string]any{"slug": created.Slug})
	if isErr || len(content) != 2 || content[1]["type"] != "image" || content[1]["mimeType"] != "image/png" {
		t.Fatalf("get_project_qrcode failed: %v %+v", isErr, content)
	}
	pngBytes, err := base64.StdEncoding.DecodeString(content[1]["data"].(string))
	if err != nil || !bytes.HasPrefix(pngBytes, []byte("\x89PNG")) {
		t.Fatalf("invalid QR PNG from MCP")
	}

	isErr, content = mcpToolCall(t, h, apiKey, 11, "get_stats", map[string]any{"days": 7, "lite": true})
	if isErr || !strings.Contains(content[0]["text"].(string), "Hours") {
		t.Fatalf("get_stats failed: %v %+v", isErr, content)
	}
	isErr, content = mcpToolCall(t, h, apiKey, 12, "list_visits", map[string]any{"slug": created.Slug})
	if isErr || !strings.Contains(content[0]["text"].(string), `"Items"`) {
		t.Fatalf("list_visits failed: %v %+v", isErr, content)
	}

	// 3. Asset upload / list / delete via MCP
	var imgBuf bytes.Buffer
	if err := png.Encode(&imgBuf, image.NewRGBA(image.Rect(0, 0, 2, 2))); err != nil {
		t.Fatal(err)
	}
	isErr, content = mcpToolCall(t, h, apiKey, 13, "upload_asset", map[string]any{
		"filename":       "mcp.png",
		"content_base64": base64.StdEncoding.EncodeToString(imgBuf.Bytes()),
	})
	if isErr {
		t.Fatalf("upload_asset failed: %+v", content)
	}
	var uploaded []Asset
	if err := json.Unmarshal([]byte(content[0]["text"].(string)), &uploaded); err != nil || len(uploaded) != 1 {
		t.Fatalf("unexpected upload_asset output: %+v", content)
	}
	isErr, _ = mcpToolCall(t, h, apiKey, 14, "list_assets", map[string]any{})
	if isErr {
		t.Fatal("list_assets failed")
	}
	isErr, _ = mcpToolCall(t, h, apiKey, 15, "delete_asset", map[string]any{"id": uploaded[0].ID})
	if isErr {
		t.Fatal("delete_asset failed")
	}

	isErr, _ = mcpToolCall(t, h, apiKey, 16, "delete_project", map[string]any{"slug": created.Slug})
	if isErr {
		t.Fatal("delete_project failed")
	}

	// 4. Audit logs record "MCP <tool>"
	isErr, content = mcpToolCall(t, h, apiKey, 17, "list_audit_logs", map[string]any{})
	if isErr || !strings.Contains(content[0]["text"].(string), "MCP create_project") {
		t.Fatalf("audit logs missing MCP entries: %v %+v", isErr, content)
	}

	// 5. Scope rejection returns isError: true
	isErr, content = mcpToolCall(t, h, apiKey, 18, "get_settings", map[string]any{})
	if !isErr || !strings.Contains(content[0]["text"].(string), "403") {
		t.Fatalf("expected 403 tool error, got isErr=%v content=%+v", isErr, content)
	}

	// 6. IP restriction rejects untrusted IP at /mcp
	badIPReq := httptest.NewRequest(http.MethodPost, testBase+"/mcp", strings.NewReader(`{"jsonrpc":"2.0","id":19,"method":"ping"}`))
	badIPReq.RemoteAddr = "203.0.113.55:1234"
	badIPReq.Header.Set("Authorization", "Bearer "+apiKey)
	badIPW := httptest.NewRecorder()
	h.ServeHTTP(badIPW, badIPReq)
	if badIPW.Code != http.StatusUnauthorized {
		t.Fatalf("expected 401 for mismatched IP, got %d", badIPW.Code)
	}

	// 7. Quota exhaustion returns isError: true
	quotaKey := parsed[map[string]string](t, f.call("POST", "/api/keys", Key{
		Name:   "quota-1",
		Quota:  1,
		Scopes: []string{"short:read"},
	}, 200))["Token"]
	isErr, _ = mcpToolCall(t, h, quotaKey, 20, "list_projects", map[string]any{})
	if isErr {
		t.Fatal("first quota-1 call should succeed")
	}
	isErr, content = mcpToolCall(t, h, quotaKey, 21, "list_projects", map[string]any{})
	if !isErr || !strings.Contains(content[0]["text"].(string), "429") {
		t.Fatalf("expected 429 on second call, got isErr=%v content=%+v", isErr, content)
	}
}

func TestMCPStdioEndToEnd(t *testing.T) {
	f := setup(t)
	apiKey := parsed[map[string]string](t, f.call("POST", "/api/keys", Key{
		Name:   "mcp-stdio",
		Scopes: []string{"short:create", "short:read"},
	}, 200))["Token"]

	input := strings.Join([]string{
		`{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-03-26"}}`,
		`{"jsonrpc":"2.0","method":"notifications/initialized"}`,
		`{"jsonrpc":"2.0","id":2,"method":"tools/list"}`,
		`{"jsonrpc":"2.0","id":3,"method":"tools/call","params":{"name":"create_project","arguments":{"kind":"short","title":"Stdio项目","targets":[{"url":"https://example.org/stdio"}]}}}`,
		`{"jsonrpc":"2.0","id":4,"method":"tools/call","params":{"name":"list_projects","arguments":{"kind":"short"}}}`,
	}, "\n") + "\n"

	var out bytes.Buffer
	if err := f.serveMCPStdio(context.Background(), strings.NewReader(input), &out, apiKey, f.handler); err != nil {
		t.Fatalf("serveMCPStdio failed: %v", err)
	}

	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatalf("expected 4 stdio responses (notification excluded), got %d:\n%s", len(lines), out.String())
	}
	if !strings.Contains(lines[0], `"2025-03-26"`) {
		t.Fatalf("unexpected initialize response: %s", lines[0])
	}
	if !strings.Contains(lines[1], `"create_project"`) || !strings.Contains(lines[1], `"list_projects"`) {
		t.Fatalf("unexpected tools/list response: %s", lines[1])
	}
	if !strings.Contains(lines[2], "Stdio项目") || !strings.Contains(lines[3], "Stdio项目") {
		t.Fatalf("unexpected tool call responses:\n%s\n%s", lines[2], lines[3])
	}
}
