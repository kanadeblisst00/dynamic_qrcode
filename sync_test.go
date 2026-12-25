package main

import (
	"bytes"
	"context"
	"encoding/base64"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func makeTestPNG(t *testing.T, shade uint8) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 16, 16))
	for y := 0; y < 16; y++ {
		for x := 0; x < 16; x++ {
			img.Set(x, y, color.RGBA{R: shade, G: 128, B: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("encode png: %v", err)
	}
	return buf.Bytes()
}

func TestChooseFromMemberLimitAndStickyBypass(t *testing.T) {
	targets := []Target{
		{ID: "t1", Label: "1群", MemberCount: 200, MemberLimit: 200},
		{ID: "t2", Label: "2群", MemberCount: 85, MemberLimit: 200},
		{ID: "t3", Label: "3群", MemberCount: 10, MemberLimit: 0},
	}
	// Even when sticky previous points to t1, a full group (MemberCount >= MemberLimit) must be skipped.
	got, ok, repeat := chooseFrom(targets, "sequence", "iOS", 0, "t1")
	if !ok || repeat || got.ID != "t2" {
		t.Fatalf("chooseFrom with full sticky target = (%+v, %v, %v), want (t2, true, false)", got, ok, repeat)
	}

	// Sticky still pins to t2 while below member limit.
	got, ok, repeat = chooseFrom(targets, "sequence", "iOS", 0, "t2")
	if !ok || !repeat || got.ID != "t2" {
		t.Fatalf("chooseFrom with available sticky target = (%+v, %v, %v), want (t2, true, true)", got, ok, repeat)
	}

	// When t2 also reaches member limit, fall through to t3 (unlimited).
	targets[1].MemberCount = 201
	got, ok, repeat = chooseFrom(targets, "sequence", "iOS", 0, "t2")
	if !ok || repeat || got.ID != "t3" {
		t.Fatalf("chooseFrom after t2 full = (%+v, %v, %v), want (t3, true, false)", got, ok, repeat)
	}

	// When all targets have MemberLimit reached, no target is available.
	targets[2].MemberLimit = 10
	_, ok, _ = chooseFrom(targets, "sequence", "iOS", 0, "t3")
	if ok {
		t.Fatalf("expected no available target when all targets reached MemberLimit")
	}
}

func TestChooseFromSkipsPendingSyncTargets(t *testing.T) {
	targets := []Target{
		{ID: "p1", Label: "待同步1", AutoManaged: true},
		{ID: "r1", Label: "已就绪1", Image: "/media/0123456789abcdef0123456789abcdef", AutoManaged: true},
		{ID: "p2", Label: "待同步2", AutoManaged: true, Device: "iOS"},
	}

	// Pending-sync target is skipped in sequence/round/random/device modes and even if pinned by sticky.
	for _, mode := range []string{"sequence", "round", "random", "device"} {
		got, ok, repeat := chooseFrom(targets, mode, "iOS", 0, "p1")
		if !ok || repeat || got.ID != "r1" {
			t.Fatalf("chooseFrom(mode=%s, prev=p1) = (%+v, %v, %v), want (r1, true, false)", mode, got, ok, repeat)
		}
	}

	// Only pending-sync targets -> no target available.
	onlyPending := []Target{
		{ID: "p1", Label: "待同步1", AutoManaged: true},
		{ID: "p2", Label: "待同步2", AutoManaged: true},
	}
	if got, ok, _ := chooseFrom(onlyPending, "sequence", "iOS", 0, ""); ok {
		t.Fatalf("expected no available target for only pending-sync targets, got %+v", got)
	}

	// Once synced with an image, the target becomes allocatable immediately.
	onlyPending[0].Image = "/media/aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa"
	got, ok, repeat := chooseFrom(onlyPending, "sequence", "iOS", 0, "")
	if !ok || repeat || got.ID != "p1" {
		t.Fatalf("chooseFrom after image synced = (%+v, %v, %v), want (p1, true, false)", got, ok, repeat)
	}

	// Tabbed mode skips a group whose targets are all pending-sync while keeping ready groups.
	tabTargets := []Target{
		{ID: "wx_pending", Group: "微信", Label: "微信待同步", AutoManaged: true},
		{ID: "ali_ready", Group: "支付宝", Label: "支付宝已就绪", Image: "/media/bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb"},
	}
	items, ok, repeat := chooseTargets(Project{Tabs: true, Mode: "sequence", Targets: tabTargets}, "iOS", "wx_pending,ali_ready")
	if !ok || !repeat || len(items) != 1 || items[0].ID != "ali_ready" {
		t.Fatalf("chooseTargets with pending tab = (%+v, ok=%v, repeat=%v), want [ali_ready]", items, ok, repeat)
	}
}

func runValidateProblem(q *request, p *Project, old Project) (prob problem, panicked bool) {
	defer func() {
		if r := recover(); r != nil {
			if pr, ok := r.(problem); ok {
				prob = pr
				panicked = true
				return
			}
			panic(r)
		}
	}()
	q.validate(p, old)
	return problem{}, false
}

func TestValidatePendingSyncPlaceholderUnit(t *testing.T) {
	q := &request{app: &app{base: testBase}, user: User{ID: 1, Admin: true}}

	// Manual group target without image or URL is rejected.
	p1 := Project{Kind: "group", Title: "群1", Targets: []Target{{Label: "1群"}}}
	if prob, bad := runValidateProblem(q, &p1, Project{}); !bad || prob.status != 400 {
		t.Fatalf("expected 400 for manual empty group target, got panicked=%v prob=%+v", bad, prob)
	}

	// Service target with AutoManaged=true still cannot omit image/URL.
	pSvc := Project{Kind: "service", Title: "客服1", Targets: []Target{{Label: "客服", AutoManaged: true}}}
	if prob, bad := runValidateProblem(q, &pSvc, Project{}); !bad || prob.status != 400 {
		t.Fatalf("expected 400 for empty service target even with AutoManaged, got panicked=%v prob=%+v", bad, prob)
	}

	// Group target with AutoManaged=true is allowed without image/URL.
	pAuto := Project{Kind: "group", Title: "自动同步群", Targets: []Target{{Label: "待同步群1", AutoManaged: true, MemberLimit: 200}}}
	if prob, bad := runValidateProblem(q, &pAuto, Project{}); bad {
		t.Fatalf("expected pending-sync placeholder to pass validate, got %+v", prob)
	}
	if !pAuto.Targets[0].AutoManaged || !pAuto.Targets[0].pendingSync() || pAuto.Targets[0].ID == "" {
		t.Fatalf("unexpected validated placeholder target: %+v", pAuto.Targets[0])
	}

	// Unsynced placeholder: unchecking AutoManaged without image/URL fails.
	editUnchecked := pAuto
	editUnchecked.Targets = []Target{{ID: pAuto.Targets[0].ID, Label: "待同步群1", AutoManaged: false}}
	if prob, bad := runValidateProblem(q, &editUnchecked, pAuto); !bad || prob.status != 400 {
		t.Fatalf("expected 400 when unchecking AutoManaged on empty target, got panicked=%v prob=%+v", bad, prob)
	}

	// Unsynced placeholder: unchecking AutoManaged while supplying URL converts to manual target.
	editManual := pAuto
	editManual.Targets = []Target{{ID: pAuto.Targets[0].ID, Label: "改手动", URL: "https://example.org/manual", AutoManaged: false}}
	if prob, bad := runValidateProblem(q, &editManual, pAuto); bad {
		t.Fatalf("expected manual conversion to pass validate, got %+v", prob)
	}
	if editManual.Targets[0].AutoManaged || editManual.Targets[0].pendingSync() {
		t.Fatalf("expected AutoManaged=false after converting unsynced placeholder, got %+v", editManual.Targets[0])
	}

	// Synced target with telemetry: legacy PUT omitting AutoManaged preserves AutoManaged=true.
	syncedOld := Project{
		Kind:  "group",
		Slug:  "grp-synced",
		Title: "已同步群",
		Targets: []Target{{
			ID:          "t1",
			Label:       "1群",
			Image:       "https://cdn.example.org/qr.png",
			ExternalKey: "10001@chatroom",
			SyncedBy:    "node-1",
			QRUpdatedAt: 1760000000,
			AutoManaged: true,
		}},
	}
	legacyEdit := syncedOld
	legacyEdit.Targets = []Target{{
		ID:          "t1",
		Label:       "1群改名",
		Image:       "https://cdn.example.org/qr.png",
		AutoManaged: false,
	}}
	if prob, bad := runValidateProblem(q, &legacyEdit, syncedOld); bad {
		t.Fatalf("expected legacy edit on synced target to pass, got %+v", prob)
	}
	if !legacyEdit.Targets[0].AutoManaged || legacyEdit.Targets[0].ExternalKey != "10001@chatroom" {
		t.Fatalf("expected legacy edit to preserve AutoManaged and ExternalKey, got %+v", legacyEdit.Targets[0])
	}

	// MCP target mapping forwards auto_managed.
	goTargets := toGoTargets([]mcpTargetInput{{Label: "MCP占位", AutoManaged: true, MemberLimit: 200}})
	if len(goTargets) != 1 || !goTargets[0].AutoManaged || !goTargets[0].pendingSync() || goTargets[0].MemberLimit != 200 {
		t.Fatalf("unexpected toGoTargets output: %+v", goTargets)
	}
}

func TestDecodeSyncImageValidation(t *testing.T) {
	pngBytes := makeTestPNG(t, 42)
	b64 := base64.StdEncoding.EncodeToString(pngBytes)

	raw, mime, ext, ok := decodeSyncImage(b64)
	if !ok || mime != "image/png" || ext != ".png" || !bytes.Equal(raw, pngBytes) {
		t.Fatalf("decodeSyncImage valid png failed: ok=%v mime=%q ext=%q len=%d", ok, mime, ext, len(raw))
	}

	raw2, mime2, ext2, ok2 := decodeSyncImage("data:image/png;base64," + b64)
	if !ok2 || mime2 != "image/png" || ext2 != ".png" || !bytes.Equal(raw2, pngBytes) {
		t.Fatalf("decodeSyncImage data URI failed: ok=%v mime=%q ext=%q", ok2, mime2, ext2)
	}

	for _, bad := range []string{
		"",
		"not-base64!!!",
		base64.StdEncoding.EncodeToString([]byte("plain text is not an image")),
		"data:image/png;base64",
	} {
		if _, _, _, ok := decodeSyncImage(bad); ok {
			t.Fatalf("expected decodeSyncImage(%q) to fail", bad)
		}
	}
}

func TestLandingTemplateMemberCountPrivacy(t *testing.T) {
	p := Project{
		Slug:            "vip-room",
		Kind:            "group",
		Title:           "交流群",
		Mode:            "sequence",
		ShowMemberCount: false,
	}
	items := []Target{{
		ID:              "t1",
		Label:           "1群",
		Image:           "https://example.org/media/0123456789abcdef0123456789abcdef",
		MemberCount:     158,
		MemberLimit:     200,
		MemberUpdatedAt: 1760000000,
		ExternalKey:     "secret_room_999@chatroom",
		QRSourceURL:     "https://weixin.qq.com/g/secret-token",
		QRImageHash:     "deadbeef",
	}}

	w := httptest.NewRecorder()
	render(w, 200, object{"P": p, "Items": items, "Cover": items[0].Image, "Receipt": "r1", "Online": false})
	html := w.Body.String()
	if strings.Contains(html, "当前群人数") {
		t.Fatalf("member count should be hidden when ShowMemberCount=false:\n%s", html)
	}
	for _, secret := range []string{"secret_room_999@chatroom", "secret-token", "deadbeef"} {
		if strings.Contains(html, secret) {
			t.Fatalf("landing HTML leaked internal metadata %q", secret)
		}
	}

	p.ShowMemberCount = true
	w2 := httptest.NewRecorder()
	render(w2, 200, object{"P": p, "Items": items, "Cover": items[0].Image, "Receipt": "r2", "Online": false})
	html2 := w2.Body.String()
	if !strings.Contains(html2, "当前群人数") || !strings.Contains(html2, "158") || !strings.Contains(html2, "/ 200") {
		t.Fatalf("expected member count badge when ShowMemberCount=true:\n%s", html2)
	}
	if strings.Contains(html2, "secret_room_999@chatroom") {
		t.Fatalf("landing HTML leaked ExternalKey when ShowMemberCount=true")
	}
}

func TestMCPSyncGroupTargetSchema(t *testing.T) {
	tool, ok := mcpToolIndex["sync_group_target"]
	if !ok {
		t.Fatalf("missing sync_group_target MCP tool")
	}
	props := tool.InputSchema["properties"].(map[string]any)
	for _, field := range []string{
		"slug", "worker_id", "target_id", "external_key", "member_count", "member_limit",
		"member_source", "qr_image_base64", "qr_url", "qr_image_hash",
		"lease_epoch", "lease_token", "auto_create_claim_token",
	} {
		if _, exists := props[field]; !exists {
			t.Fatalf("sync_group_target missing schema property %q", field)
		}
	}
	tProps := targetArraySchema()["items"].(map[string]any)["properties"].(map[string]any)
	for _, field := range []string{"member_limit", "auto_managed"} {
		if _, exists := tProps[field]; !exists {
			t.Fatalf("targetArraySchema missing %s", field)
		}
	}
}

func acquireLease(t *testing.T, client *fixture, workerID, slug, targetID, externalKey string) (int64, string) {
	t.Helper()
	res := parsed[syncPollResponse](t, client.call("POST", "/api/sync/poll", object{
		"WorkerID": workerID,
		"Name":     workerID,
		"Targets": []object{
			{"Slug": slug, "TargetID": targetID, "ExternalKey": externalKey},
		},
	}, 200))
	if len(res.Targets) != 1 || res.Targets[0].Role != "active" {
		t.Fatalf("expected active lease for (%s, %s), got %+v", slug, externalKey, res.Targets)
	}
	return res.Targets[0].LeaseEpoch, res.Targets[0].LeaseToken
}

func TestGroupTargetSyncFlow(t *testing.T) {
	f := setup(t)
	now := time.Date(2026, 12, 22, 10, 0, 0, 0, time.FixedZone("CST", 8*3600))
	f.app.now = func() time.Time { return now }

	img1 := makeTestPNG(t, 10)
	img2 := makeTestPNG(t, 200)
	b64_1 := base64.StdEncoding.EncodeToString(img1)
	b64_2 := base64.StdEncoding.EncodeToString(img2)
	hash1 := digestBytes(img1)

	p := f.create(Project{
		Kind:            "group",
		Title:           "官方交流群",
		Mode:            "sequence",
		Sticky:          true,
		ShowMemberCount: true,
		Targets: []Target{
			{Label: "1群", URL: "https://example.org/init1", MemberLimit: 200},
			{Label: "2群", URL: "https://example.org/init2", MemberLimit: 200},
		},
	})
	t1, t2 := p.Targets[0].ID, p.Targets[1].ID

	// Non-group project rejects sync.
	shortProj := f.create(sample("short"))
	syncKey := f.scoped("group:read", "group:update", "assets:upload", "short:update")
	syncKey.call("POST", "/api/projects/"+shortProj.Slug+"/targets/sync", object{
		"WorkerID":     "worker-1",
		"TargetID":     shortProj.Targets[0].ID,
		"ExternalKey":  "10001@chatroom",
		"MemberCount":  10,
		"MemberSource": "memory",
		"LeaseEpoch":   1,
		"LeaseToken":   "dummy",
	}, 400)

	// Acquire lease for t1 (10001@chatroom) via /api/sync/poll.
	epoch1, tok1 := acquireLease(t, syncKey, "worker-1", p.Slug, t1, "10001@chatroom")

	// Missing assets:upload fails when uploading an image, but succeeds for member-count-only sync.
	noUploadKey := f.scoped("group:update")
	noUploadKey.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"WorkerID":      "worker-1",
		"TargetID":      t1,
		"ExternalKey":   "10001@chatroom",
		"MemberCount":   50,
		"MemberSource":  "memory",
		"QRImageBase64": b64_1,
		"LeaseEpoch":    epoch1,
		"LeaseToken":    tok1,
	}, 403)
	noUploadKey.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"WorkerID":     "worker-1",
		"TargetID":     t1,
		"ExternalKey":  "10001@chatroom",
		"MemberCount":  55,
		"MemberSource": "memory",
		"LeaseEpoch":   epoch1,
		"LeaseToken":   tok1,
	}, 200)

	// Full sync with image upload succeeds and creates an asset.
	res1 := parsed[struct {
		Version         int
		ImageChanged    bool
		NeedImageUpload bool
		RetiredOldAsset string
		Target          Target
	}](t, syncKey.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"WorkerID":      "worker-1",
		"TargetID":      t1,
		"ExternalKey":   "10001@chatroom",
		"MemberCount":   120,
		"MemberLimit":   200,
		"MemberSource":  "memory",
		"QRImageBase64": b64_1,
		"QRURL":         "https://weixin.qq.com/g/group1_v1",
		"QRNote":        "该二维码7天内有效",
		"QRExpiresAt":   f.now().Unix() + 7*86400,
		"LeaseEpoch":    epoch1,
		"LeaseToken":    tok1,
	}, 200))
	if !res1.ImageChanged || res1.Target.MemberCount != 120 || res1.Target.QRImageHash != hash1 || !strings.HasPrefix(res1.Target.Image, "/media/") {
		t.Fatalf("unexpected sync result 1: %+v", res1)
	}
	firstAssetID := strings.TrimPrefix(res1.Target.Image, "/media/")

	// Lightweight sync with matching QRImageHash skips upload and does NOT ask for image.
	resHashMatch := parsed[struct {
		ImageChanged    bool
		NeedImageUpload bool
		Target          Target
	}](t, syncKey.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"WorkerID":     "worker-1",
		"TargetID":     t1,
		"ExternalKey":  "10001@chatroom",
		"MemberCount":  125,
		"MemberSource": "memory",
		"QRImageHash":  hash1,
		"LeaseEpoch":   epoch1,
		"LeaseToken":   tok1,
	}, 200))
	if resHashMatch.ImageChanged || resHashMatch.NeedImageUpload || resHashMatch.Target.MemberCount != 125 {
		t.Fatalf("unexpected hash-match sync result: %+v", resHashMatch)
	}

	// Lightweight sync with mismatched QRImageHash sets NeedImageUpload=true while still updating MemberCount.
	resHashMiss := parsed[struct {
		ImageChanged    bool
		NeedImageUpload bool
		Target          Target
	}](t, syncKey.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"WorkerID":     "worker-1",
		"TargetID":     t1,
		"ExternalKey":  "10001@chatroom",
		"MemberCount":  130,
		"MemberSource": "memory",
		"QRImageHash":  digestBytes(img2),
		"LeaseEpoch":   epoch1,
		"LeaseToken":   tok1,
	}, 200))
	if resHashMiss.ImageChanged || !resHashMiss.NeedImageUpload || resHashMiss.Target.MemberCount != 130 {
		t.Fatalf("unexpected hash-miss sync result: %+v", resHashMiss)
	}

	// Syncing new image replaces asset and retires old unreferenced asset into grace queue (30m).
	res2 := parsed[struct {
		ImageChanged    bool
		RetiredOldAsset string
		Target          Target
	}](t, syncKey.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"WorkerID":      "worker-1",
		"TargetID":      t1,
		"ExternalKey":   "10001@chatroom",
		"MemberCount":   135,
		"MemberSource":  "memory",
		"QRImageBase64": b64_2,
		"LeaseEpoch":    epoch1,
		"LeaseToken":    tok1,
	}, 200))
	if !res2.ImageChanged || res2.RetiredOldAsset != firstAssetID || res2.Target.Image == res1.Target.Image {
		t.Fatalf("expected old asset %s retired on image replacement: %+v", firstAssetID, res2)
	}
	// Old asset stays readable during 30-min grace period, hidden from /api/assets, and purged after grace expires.
	f.call("GET", "/media/"+firstAssetID, nil, 200)
	f.call("GET", res2.Target.Image, nil, 200)
	for _, a := range parsed[[]Asset](t, f.call("GET", "/api/assets", nil, 200)) {
		if a.ID == firstAssetID {
			t.Fatalf("retired asset %s should be hidden from /api/assets", firstAssetID)
		}
	}

	// Full project PUT from console preserves synced telemetry on t1.
	current := f.get(p.Slug)
	current.Title = "官方交流群（改名）"
	updated := f.edit(current)
	if updated.Targets[0].MemberCount != 135 || updated.Targets[0].QRImageHash != digestBytes(img2) {
		t.Fatalf("PUT clobbered synced metadata: %+v", updated.Targets[0])
	}

	// Visitor visits and gets sticky bound to t1.
	guest := *f
	guest.auth = nil
	firstVisit := guest.raw("GET", "/s/"+p.Slug, nil, "")
	if firstVisit.Code != 200 || !strings.Contains(firstVisit.Body.String(), `data-id="`+t1+`"`) || !strings.Contains(firstVisit.Body.String(), "135") {
		t.Fatalf("unexpected first visit: status=%d", firstVisit.Code)
	}
	stickyCookie := firstVisit.Result().Cookies()[0]

	// Sync t1 to 200 members (full) -> reaches MemberLimit and switches sticky visitor to t2.
	resFull := parsed[struct {
		ReachedMemberLimit bool
	}](t, syncKey.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"WorkerID":     "worker-1",
		"TargetID":     t1,
		"ExternalKey":  "10001@chatroom",
		"MemberCount":  200,
		"MemberSource": "memory",
		"LeaseEpoch":   epoch1,
		"LeaseToken":   tok1,
	}, 200))
	if !resFull.ReachedMemberLimit {
		t.Fatalf("expected ReachedMemberLimit=true")
	}

	req2 := httptest.NewRequest("GET", testBase+"/s/"+p.Slug, nil)
	req2.RemoteAddr = "127.0.0.1:33220"
	req2.AddCookie(stickyCookie)
	w2 := httptest.NewRecorder()
	f.handler.ServeHTTP(w2, req2)
	if w2.Code != http.StatusOK || !strings.Contains(w2.Body.String(), `data-id="`+t2+`"`) {
		t.Fatalf("expected sticky visitor switched to t2 after t1 reached member limit, status=%d", w2.Code)
	}

	// CreateIfMissing by ExternalKey under acquired lease generates a PNG asset and leaves Target.URL empty.
	epoch3, tok3 := acquireLease(t, syncKey, "worker-1", p.Slug, "", "10003@chatroom")
	resNew := parsed[struct {
		Created      bool
		ImageChanged bool
		Target       Target
	}](t, syncKey.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"WorkerID":        "worker-1",
		"ExternalKey":     "10003@chatroom",
		"CreateIfMissing": true,
		"Label":           "3群",
		"MemberCount":     12,
		"MemberLimit":     200,
		"MemberSource":    "memory",
		"QRURL":           "https://weixin.qq.com/g/group3",
		"LeaseEpoch":      epoch3,
		"LeaseToken":      tok3,
	}, 200))
	if !resNew.Created || !resNew.ImageChanged || resNew.Target.URL != "" || !strings.HasPrefix(resNew.Target.Image, "/media/") {
		t.Fatalf("unexpected CreateIfMissing result: %+v", resNew)
	}

	// Advance past 30-min grace period and verify retired asset is physically deleted.
	now = now.Add(time.Duration(syncAssetGraceSeconds+10) * time.Second)
	f.app.runSyncMaintenance(context.Background())
	f.call("GET", "/media/"+firstAssetID, nil, 404)
}

func TestGroupPendingSyncPlaceholderFlow(t *testing.T) {
	f := setup(t)
	now := time.Date(2026, 12, 25, 15, 0, 0, 0, time.FixedZone("CST", 8*3600))
	f.app.now = func() time.Time { return now }

	// Manual group target without image/url is still rejected.
	f.call("POST", "/api/projects", Project{
		Kind:    "group",
		Title:   "缺少二维码",
		Targets: []Target{{Label: "1群"}},
	}, 400)

	// Service project cannot bypass image/url check via AutoManaged.
	f.call("POST", "/api/projects", Project{
		Kind:    "service",
		Title:   "客服占位非法",
		Targets: []Target{{Label: "客服1", AutoManaged: true}},
	}, 400)

	// Group project allows creating pending-sync placeholder target(s) without image or url.
	p := f.create(Project{
		Kind:  "group",
		Title: "自动同步群",
		Mode:  "sequence",
		Targets: []Target{
			{Label: "待同步群1", AutoManaged: true, MemberLimit: 200},
		},
	})
	if len(p.Targets) != 1 || !p.Targets[0].AutoManaged || p.Targets[0].Image != "" || p.Targets[0].URL != "" {
		t.Fatalf("unexpected pending-sync placeholder target: %+v", p.Targets)
	}
	t1 := p.Targets[0].ID

	// Public visitor gets 410 while the only target is pending sync (never 422 / empty QR).
	guest := *f
	guest.auth = nil
	guest.call("GET", "/s/"+p.Slug, nil, 410)

	// Editing an unsynced placeholder: unchecking AutoManaged without image/url fails.
	badEdit := f.get(p.Slug)
	badEdit.Targets[0].AutoManaged = false
	f.call("PUT", "/api/projects/"+p.Slug, badEdit, 400)

	// Adding a second unsynced placeholder, then converting it to a manual target succeeds.
	cur := f.get(p.Slug)
	cur.Targets = append(cur.Targets, Target{Label: "临时占位", AutoManaged: true})
	cur = f.edit(cur)
	cur.Targets[1].AutoManaged = false
	cur.Targets[1].URL = "https://example.org/manual-group"
	cur = f.edit(cur)
	if cur.Targets[1].AutoManaged {
		t.Fatalf("expected unsynced placeholder to allow turning off AutoManaged when converted to manual target")
	}
	// Remove manual target so only pending-sync target t1 remains for sync lifecycle checks.
	cur.Targets = cur.Targets[:1]
	cur = f.edit(cur)

	// Plugin polls and sees Exists=true, AutoManaged=true, HasLiveAsset=false, QRUpdatedAt=0.
	syncKey := f.scoped("group:read", "group:update", "assets:upload")
	pollResp := parsed[syncPollResponse](t, syncKey.call("POST", "/api/sync/poll", object{
		"WorkerID": "worker-1",
		"Name":     "节点1",
		"Targets": []object{
			{"Slug": p.Slug, "TargetID": t1, "ExternalKey": "20001@chatroom"},
		},
	}, 200))
	if len(pollResp.Targets) != 1 || pollResp.Targets[0].Role != "active" {
		t.Fatalf("unexpected poll result: %+v", pollResp.Targets)
	}
	snap := pollResp.Targets[0].Target
	if !snap.Exists || !snap.AutoManaged || snap.HasLiveAsset || snap.QRUpdatedAt != 0 {
		t.Fatalf("unexpected pending-sync target snapshot: %+v", snap)
	}
	epoch, tok := pollResp.Targets[0].LeaseEpoch, pollResp.Targets[0].LeaseToken

	// Member-only sync updates count but target still stays hidden from public visits until QR arrives.
	syncKey.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"WorkerID":     "worker-1",
		"TargetID":     t1,
		"ExternalKey":  "20001@chatroom",
		"MemberCount":  18,
		"MemberSource": "memory",
		"LeaseEpoch":   epoch,
		"LeaseToken":   tok,
	}, 200)
	guest.call("GET", "/s/"+p.Slug, nil, 410)

	// Uploading QR via sync activates the placeholder target for public routing immediately.
	qrB64 := base64.StdEncoding.EncodeToString(makeTestPNG(t, 88))
	syncRes := parsed[struct {
		ImageChanged bool
		Target       Target
	}](t, syncKey.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"WorkerID":      "worker-1",
		"TargetID":      t1,
		"ExternalKey":   "20001@chatroom",
		"MemberCount":   18,
		"MemberSource":  "memory",
		"QRImageBase64": qrB64,
		"LeaseEpoch":    epoch,
		"LeaseToken":    tok,
	}, 200))
	if !syncRes.ImageChanged || !strings.HasPrefix(syncRes.Target.Image, "/media/") {
		t.Fatalf("expected QR upload to succeed: %+v", syncRes)
	}

	visitResp := guest.raw("GET", "/s/"+p.Slug, nil, "")
	if visitResp.Code != http.StatusOK || !strings.Contains(visitResp.Body.String(), `data-id="`+t1+`"`) {
		t.Fatalf("expected synced target to become publicly available, status=%d", visitResp.Code)
	}

	// Legacy PUT omitting AutoManaged still preserves AutoManaged=true once target has sync telemetry.
	legacyEdit := f.get(p.Slug)
	legacyEdit.Targets[0].AutoManaged = false
	afterLegacy := f.edit(legacyEdit)
	if !afterLegacy.Targets[0].AutoManaged {
		t.Fatalf("expected synced target to preserve AutoManaged on legacy PUT")
	}
}
