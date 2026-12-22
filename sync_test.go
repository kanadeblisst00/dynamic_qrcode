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
	if _, exists := tProps["member_limit"]; !exists {
		t.Fatalf("targetArraySchema missing member_limit")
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
