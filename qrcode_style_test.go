package main

import (
	"bytes"
	"encoding/base64"
	"image/png"
	"math"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/skip2/go-qrcode"
)

func TestEncodeStyledGroupQRAllThemes(t *testing.T) {
	styles := []string{qrStyleWeChat, qrStyleEmerald, qrStyleDots, qrStyleAmber, qrStyleCoral}
	urls := []string{
		"https://weixin.qq.com/g/AQYAABcDeFgHiJkLmNoPqRsTuVwXyZ012345",
		"https://weixin.qq.com/g/AwYAAK8x9pL0mN1qR2sT3uV4wX5yZ6aB7cD8eF9gH0iJ1kL2mN3oP4qR5sT6",
		"https://example.org/short",
	}
	previewDir := os.Getenv("QR_PREVIEW_DIR")

	for _, style := range styles {
		for i, u := range urls {
			raw, err := encodeStyledGroupQR(u, style, defaultGroupQRSize)
			if err != nil {
				t.Fatalf("encodeStyledGroupQR(%q, %q) failed: %v", u, style, err)
			}
			img, err := png.Decode(bytes.NewReader(raw))
			if err != nil {
				t.Fatalf("png.Decode(%s) failed: %v", style, err)
			}
			b := img.Bounds()
			if b.Dx() != defaultGroupQRSize || b.Dy() != defaultGroupQRSize {
				t.Fatalf("style=%s unexpected dimensions %dx%d", style, b.Dx(), b.Dy())
			}

			// Quiet zone corners must remain pure white.
			for _, pt := range [][2]int{{0, 0}, {b.Dx() - 1, 0}, {0, b.Dy() - 1}, {b.Dx() - 1, b.Dy() - 1}} {
				r, g, bl, _ := img.At(pt[0], pt[1]).RGBA()
				if r>>8 < 250 || g>>8 < 250 || bl>>8 < 250 {
					t.Fatalf("style=%s corner (%d,%d) not white: rgb=(%d,%d,%d)", style, pt[0], pt[1], r>>8, g>>8, bl>>8)
				}
			}

			// Verify rendered module center sampling matches original Level-H QR matrix 100% outside center hole.
			qr, err := qrcode.New(u, qrcode.High)
			if err != nil {
				t.Fatalf("qrcode.New failed: %v", err)
			}
			qr.DisableBorder = true
			bitmap := qr.Bitmap()
			n := len(bitmap)
			hole := centerHoleModules(n)
			mid := n / 2
			if mid-hole/2 <= 8 {
				t.Fatalf("style=%s center hole overlaps format info zone for n=%d hole=%d", style, n, hole)
			}
			if float64(hole*hole)/float64(n*n) > 0.07 {
				t.Fatalf("style=%s center hole too large for n=%d hole=%d", style, n, hole)
			}
			cell := float64(defaultGroupQRSize) / (float64(n) + 6.0)
			origin := 3.0 * cell

			for r := 0; r < n; r++ {
				py := int(math.Round(origin + (float64(r)+0.5)*cell))
				for c := 0; c < n; c++ {
					if inCenterHole(r, c, n, hole) {
						continue
					}
					px := int(math.Round(origin + (float64(c)+0.5)*cell))
					rv, gv, bv, _ := img.At(px, py).RGBA()
					// Standard Rec.601 luminance check: foreground modules must stay well below 170 on white.
					luma := 0.299*float64(rv>>8) + 0.587*float64(gv>>8) + 0.114*float64(bv>>8)
					isDark := luma < 170
					if isDark != bitmap[r][c] {
						t.Fatalf("style=%s module mismatch at (%d,%d) n=%d: renderedDark=%v want=%v (luma=%.1f)", style, r, c, n, isDark, bitmap[r][c], luma)
					}
				}
			}

			cx, cy := b.Dx()/2, b.Dy()/2
			coloredCnt, brightCnt := 0, 0
			for dy := -35; dy <= 35; dy++ {
				for dx := -35; dx <= 35; dx++ {
					rv, gv, bv, _ := img.At(cx+dx, cy+dy).RGBA()
					luma := 0.299*float64(rv>>8) + 0.587*float64(gv>>8) + 0.114*float64(bv>>8)
					if luma < 170 {
						coloredCnt++
					} else if luma > 235 {
						brightCnt++
					}
				}
			}
			if coloredCnt < 400 || brightCnt < 400 {
				t.Fatalf("style=%s center icon missing expected contrast: colored=%d bright=%d", style, coloredCnt, brightCnt)
			}

			if i == 0 && previewDir != "" {
				if err := os.MkdirAll(previewDir, 0755); err != nil {
					t.Fatalf("mkdir preview dir: %v", err)
				}
				if err := os.WriteFile(filepath.Join(previewDir, style+".png"), raw, 0644); err != nil {
					t.Fatalf("write preview %s: %v", style, err)
				}
			}
		}
	}
}

func TestQRStylePreviewEndpointAndLandingFrame(t *testing.T) {
	a := &app{base: testBase, now: time.Now}
	handler := a.routes()

	for _, style := range []string{qrStyleWeChat, qrStyleEmerald, qrStyleDots, qrStyleAmber, qrStyleCoral} {
		req := httptest.NewRequest("GET", testBase+"/api/qr-preview/"+style, nil)
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, req)
		if w.Code != http.StatusOK || w.Header().Get("Content-Type") != "image/png" {
			t.Fatalf("preview %s got status=%d ct=%q", style, w.Code, w.Header().Get("Content-Type"))
		}
		img, err := png.Decode(bytes.NewReader(w.Body.Bytes()))
		if err != nil || img.Bounds().Dx() != previewQRSize || img.Bounds().Dy() != previewQRSize {
			t.Fatalf("preview %s invalid png: err=%v bounds=%v", style, err, img.Bounds())
		}
	}

	for _, removed := range []string{"unknown", "minimal"} {
		reqBad := httptest.NewRequest("GET", testBase+"/api/qr-preview/"+removed, nil)
		wBad := httptest.NewRecorder()
		handler.ServeHTTP(wBad, reqBad)
		if wBad.Code != http.StatusNotFound {
			t.Fatalf("expected 404 for invalid/removed style %q preview, got %d", removed, wBad.Code)
		}
	}
	if got := normalizeQRStyle("minimal"); got != qrStyleWeChat {
		t.Fatalf("expected removed style to fallback to wechat, got %q", got)
	}

	// Verify landing page renders corner accents and data-qr-style attribute.
	w := httptest.NewRecorder()
	render(w, 200, object{
		"P":       Project{Slug: "grp-styled", Kind: "group", Title: "翡翠样式群", Mode: "sequence", QRStyle: qrStyleEmerald},
		"Items":   []Target{{ID: "t1", Label: "1群", Image: "https://example.org/media/0123456789abcdef0123456789abcdef"}},
		"Cover":   "https://example.org/media/0123456789abcdef0123456789abcdef",
		"QRStyle": qrStyleEmerald,
	})
	html := w.Body.String()
	for _, want := range []string{`data-qr-style="emerald"`, `class="qr-corner tl"`, `class="qr-corner br"`} {
		if !strings.Contains(html, want) {
			t.Fatalf("landing HTML missing %q", want)
		}
	}

	// Verify MCP project schema exposes qr_style.
	props := projectPropsSchema(true, true, false)
	if _, ok := props["qr_style"]; !ok {
		t.Fatalf("projectPropsSchema missing qr_style")
	}
	if got := (mcpProjectInput{QRStyle: qrStyleDots}).toProject().QRStyle; got != qrStyleDots {
		t.Fatalf("mcpProjectInput.toProject().QRStyle = %q, want %q", got, qrStyleDots)
	}
}

func TestValidateQRStyleRetentionUnit(t *testing.T) {
	q := &request{app: &app{base: testBase}, user: User{ID: 1, Admin: true}}

	// Invalid or removed project QRStyle rejected.
	for _, invalid := range []string{"neon", "minimal"} {
		badStyle := Project{Kind: "group", Title: "无效样式", QRStyle: invalid, Targets: []Target{{Label: "1群", AutoManaged: true}}}
		if prob, bad := runValidateProblem(q, &badStyle, Project{}); !bad || prob.status != 400 {
			t.Fatalf("expected 400 for invalid QRStyle %q, got panicked=%v prob=%+v", invalid, bad, prob)
		}
	}

	// Non-group project cannot set QRStyle.
	svcStyle := Project{Kind: "service", Title: "客服样式", QRStyle: qrStyleEmerald, Targets: []Target{{Label: "客服", URL: "https://example.org/s"}}}
	if prob, bad := runValidateProblem(q, &svcStyle, Project{}); !bad || prob.status != 400 {
		t.Fatalf("expected 400 for service QRStyle, got panicked=%v prob=%+v", bad, prob)
	}

	old := Project{
		Kind:    "group",
		Slug:    "grp-style",
		Title:   "样式保留群",
		QRStyle: qrStyleEmerald,
		Targets: []Target{{
			ID:          "t1",
			Label:       "1群",
			Image:       "https://cdn.example.org/qr-v1.png",
			QRSourceURL: "https://weixin.qq.com/g/sample1",
			QRStyle:     qrStyleAssetTag(qrStyleEmerald),
			AutoManaged: true,
		}},
	}

	// Legacy PUT omitting Project.QRStyle and Target.QRStyle preserves both.
	sameImg := old
	sameImg.QRStyle = ""
	sameImg.Targets = []Target{{
		ID:    "t1",
		Label: "1群改名",
		Image: "https://cdn.example.org/qr-v1.png",
	}}
	if prob, bad := runValidateProblem(q, &sameImg, old); bad {
		t.Fatalf("same image edit failed: %+v", prob)
	}
	if sameImg.QRStyle != qrStyleEmerald || sameImg.Targets[0].QRStyle != qrStyleAssetTag(qrStyleEmerald) {
		t.Fatalf("expected project and target QRStyle preserved, got project=%q target=%q", sameImg.QRStyle, sameImg.Targets[0].QRStyle)
	}

	// Manually replacing Image clears target QRStyle and QRSourceURL.
	diffImg := old
	diffImg.Targets = []Target{{
		ID:    "t1",
		Label: "1群换图",
		Image: "https://cdn.example.org/manual.png",
	}}
	if prob, bad := runValidateProblem(q, &diffImg, old); bad {
		t.Fatalf("replace image edit failed: %+v", prob)
	}
	if diffImg.Targets[0].QRStyle != "" || diffImg.Targets[0].QRSourceURL != "" {
		t.Fatalf("expected QRStyle and QRSourceURL cleared on image replacement, got %+v", diffImg.Targets[0])
	}
}

func TestGroupSyncStyledQRCodeFlow(t *testing.T) {
	f := setup(t)
	now := time.Date(2026, 12, 25, 16, 0, 0, 0, time.FixedZone("CST", 8*3600))
	f.app.now = func() time.Time { return now }

	p := f.create(Project{
		Kind:    "group",
		Title:   "微信样式同步群",
		QRStyle: qrStyleEmerald,
		Targets: []Target{
			{Label: "1群", AutoManaged: true, MemberLimit: 200},
		},
	})
	t1 := p.Targets[0].ID
	syncKey := f.scoped("group:read", "group:update", "assets:upload")
	epoch, tok := acquireLease(t, syncKey, "worker-1", p.Slug, t1, "30001@chatroom")

	// Sync with both raw image and QRURL -> stores styled 600x600 PNG in emerald style while keeping raw SHA-256.
	raw1 := makeTestPNG(t, 33)
	raw1Hash := digestBytes(raw1)
	res1 := parsed[struct {
		ImageChanged bool
		Target       Target
	}](t, syncKey.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"WorkerID":      "worker-1",
		"TargetID":      t1,
		"ExternalKey":   "30001@chatroom",
		"MemberCount":   10,
		"MemberSource":  "memory",
		"QRImageBase64": base64.StdEncoding.EncodeToString(raw1),
		"QRURL":         "https://weixin.qq.com/g/styled_group_v1",
		"LeaseEpoch":    epoch,
		"LeaseToken":    tok,
	}, 200))
	if !res1.ImageChanged || res1.Target.QRStyle != qrStyleAssetTag(qrStyleEmerald) || res1.Target.QRImageHash != raw1Hash {
		t.Fatalf("unexpected styled sync result: %+v", res1)
	}
	mediaResp := f.call("GET", res1.Target.Image, nil, 200)
	img, err := png.Decode(bytes.NewReader(mediaResp.Body.Bytes()))
	if err != nil || img.Bounds().Dx() != defaultGroupQRSize || img.Bounds().Dy() != defaultGroupQRSize {
		t.Fatalf("expected 600x600 styled PNG asset, err=%v bounds=%v", err, img.Bounds())
	}

	// Switching Project.QRStyle via PUT immediately re-renders synced target asset and preserves QRImageHash.
	cur := f.get(p.Slug)
	cur.QRStyle = qrStyleDots
	switched := f.edit(cur)
	if switched.QRStyle != qrStyleDots || switched.Targets[0].QRStyle != qrStyleAssetTag(qrStyleDots) {
		t.Fatalf("expected immediate re-render to dots style: %+v", switched.Targets[0])
	}
	if switched.Targets[0].Image == res1.Target.Image || switched.Targets[0].QRImageHash != raw1Hash {
		t.Fatalf("expected new asset with preserved raw hash: old=%s new=%s hash=%s", res1.Target.Image, switched.Targets[0].Image, switched.Targets[0].QRImageHash)
	}

	// Lightweight hash-match sync does not re-render or request upload.
	resDedup := parsed[struct {
		ImageChanged    bool
		NeedImageUpload bool
	}](t, syncKey.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"WorkerID":     "worker-1",
		"TargetID":     t1,
		"ExternalKey":  "30001@chatroom",
		"MemberCount":  12,
		"MemberSource": "memory",
		"QRImageHash":  raw1Hash,
		"LeaseEpoch":   epoch,
		"LeaseToken":   tok,
	}, 200))
	if resDedup.ImageChanged || resDedup.NeedImageUpload {
		t.Fatalf("expected hash-match dedup without image regeneration: %+v", resDedup)
	}

	// Uploading a brand-new image WITHOUT QRURL must NOT reuse stale QRSourceURL.
	raw2 := makeTestPNG(t, 180)
	resRawOnly := parsed[struct {
		ImageChanged bool
		Target       Target
	}](t, syncKey.call("POST", "/api/projects/"+p.Slug+"/targets/sync", object{
		"WorkerID":      "worker-1",
		"TargetID":      t1,
		"ExternalKey":   "30001@chatroom",
		"MemberCount":   15,
		"MemberSource":  "memory",
		"QRImageBase64": base64.StdEncoding.EncodeToString(raw2),
		"LeaseEpoch":    epoch,
		"LeaseToken":    tok,
	}, 200))
	if !resRawOnly.ImageChanged || resRawOnly.Target.QRStyle != "" || resRawOnly.Target.QRSourceURL != "" {
		t.Fatalf("expected raw-only new image to clear stale QRStyle/QRSourceURL: %+v", resRawOnly.Target)
	}
}
