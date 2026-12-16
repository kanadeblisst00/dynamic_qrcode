package main

import (
	"compress/gzip"
	"encoding/binary"
	"io"
	"net"
	"net/http/httptest"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

func buildSyntheticXDB(startIP, endIP [4]byte, region string) []byte {
	data := make([]byte, xdbMinSize)
	dataOffset := uint32(len(data))
	data = append(data, []byte(region)...)

	segOffset := uint32(len(data))
	var seg [xdbSegmentBytes]byte
	binary.LittleEndian.PutUint32(seg[0:4], binary.BigEndian.Uint32(startIP[:]))
	binary.LittleEndian.PutUint32(seg[4:8], binary.BigEndian.Uint32(endIP[:]))
	binary.LittleEndian.PutUint16(seg[8:10], uint16(len(region)))
	binary.LittleEndian.PutUint32(seg[10:14], dataOffset)
	data = append(data, seg[:]...)

	idx := xdbHeaderLen + (int(startIP[0])*256+int(startIP[1]))*8
	binary.LittleEndian.PutUint32(data[idx:idx+4], segOffset)
	binary.LittleEndian.PutUint32(data[idx+4:idx+8], segOffset)
	return data
}

func TestGeoLookup(t *testing.T) {
	a := &app{}
	for _, tc := range []struct {
		ip, wantProv, wantCity string
	}{
		{"127.0.0.1", "本地", "内网"},
		{"::1", "本地", "内网"},
		{"192.168.10.5", "本地", "内网"},
		{"10.2.3.4", "本地", "内网"},
		{"114.114.114.114", "江苏", "南京"},
		{"223.5.5.5", "浙江", "杭州"},
		{"119.29.29.29", "广东", "深圳"},
		{"180.76.76.76", "北京", "北京"},
		{"8.8.8.8", "未知", "未知"},
		{"not-an-ip", "未知", "未知"},
	} {
		prov, city := a.geoLookup(nil, tc.ip)
		if prov != tc.wantProv || city != tc.wantCity {
			t.Fatalf("geoLookup(%q) = (%q, %q), want (%q, %q)", tc.ip, prov, city, tc.wantProv, tc.wantCity)
		}
	}

	req := httptest.NewRequest("GET", "http://example.org/s/test", nil)
	req.RemoteAddr = "10.0.0.9:12345"
	req.Header.Set("X-Geo-Province", "广东省")
	req.Header.Set("X-Geo-City", "广州市")

	t.Setenv("TRUSTED_PROXY", "")
	if prov, _ := a.geoLookup(req, "8.8.8.8"); prov != "未知" {
		t.Fatalf("untrusted header leaked: %q", prov)
	}

	t.Setenv("TRUSTED_PROXY", "10.0.0.9")
	if prov, city := a.geoLookup(req, "8.8.8.8"); prov != "广东" || city != "广州" {
		t.Fatalf("trusted proxy geo = (%q, %q), want (广东, 广州)", prov, city)
	}

	xdb := buildSyntheticXDB([4]byte{8, 8, 0, 0}, [4]byte{8, 8, 255, 255}, "中国|0|四川省|成都市|电信")
	g := &geoDB{data: xdb}
	a.geo = g
	if prov, city := a.geoLookup(nil, "8.8.8.8"); prov != "四川" || city != "成都" {
		t.Fatalf("xdb lookup = (%q, %q), want (四川, 成都)", prov, city)
	}
	if prov, city := parseRegion("中国|0|上海市|0|移动"); prov != "上海" || city != "上海" {
		t.Fatalf("municipality parseRegion = (%q, %q), want (上海, 上海)", prov, city)
	}
	if prov, city := g.searchIPv4(net.ParseIP("9.9.9.9").To4()); prov != "" || city != "" {
		t.Fatalf("unexpected hit for 9.9.9.9: (%q, %q)", prov, city)
	}
}

func TestSourcePlatforms(t *testing.T) {
	cases := []struct {
		ua, wantOS, wantApp string
	}{
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) MicroMessenger/8.0.40", "iOS", "wechat"},
		{"Mozilla/5.0 (Linux; Android 14) aweme_280000", "Android", "douyin"},
		{"Mozilla/5.0 (Linux; Android 13) kuaishou/11.0", "Android", "kuaishou"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) xhs/8.0", "iOS", "xiaohongshu"},
		{"Mozilla/5.0 (Linux; Android 14) zhihu/9.0", "Android", "zhihu"},
		{"Mozilla/5.0 (Windows NT 10.0; Win64; x64) Chrome/120.0.0.0", "Windows", "Chrome"},
		{"Mozilla/5.0 (Macintosh; Intel Mac OS X 14_0) Safari/605.1.15", "Mac", "Safari"},
		{"Mozilla/5.0 (Linux; U; Android 13) AppleWebKit/537.36 Chrome/110.0 UCBrowser/15.0", "Android", "UC"},
		{"Mozilla/5.0 (Linux; Android 13) AppleWebKit/537.36 Chrome/110.0 MQQBrowser/14.0", "Android", "QQBrowser"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) CriOS/120.0.6099.119 Mobile/15E148 Safari/604.1", "iOS", "Chrome"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) EdgiOS/120.0.2210.126 Mobile/15E148 Safari/604.1", "iOS", "Edge"},
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0 like Mac OS X) FxiOS/121.0 Mobile/15E148 Safari/605.1.15", "iOS", "Firefox"},
	}
	for _, tc := range cases {
		osName, appName := source(tc.ua)
		if osName != tc.wantOS || appName != tc.wantApp {
			t.Fatalf("source(%q) = (%q, %q), want (%q, %q)", tc.ua, osName, appName, tc.wantOS, tc.wantApp)
		}
	}
}

func TestNewGrants(t *testing.T) {
	member := User{Modules: "short,assets,api"}
	mg := member.grants()
	for _, want := range []string{"account:read", "account:password", "short:read", "assets:read", "keys:read"} {
		if !slices.Contains(mg, want) {
			t.Fatalf("member missing grant %s", want)
		}
	}
	removed := []string{
		"invites:read", "invites:write",
		"announcements:read", "announcements:write",
		"support:read", "support:write", "support:manage",
	}
	for _, forbid := range removed {
		if slices.Contains(mg, forbid) {
			t.Fatalf("member unexpectedly granted %s", forbid)
		}
	}
	admin := User{Admin: true}
	ag := admin.grants()
	for _, want := range []string{"users:read", "groups:read", "settings:read", "settings:write"} {
		if !slices.Contains(ag, want) {
			t.Fatalf("admin missing grant %s", want)
		}
	}
	for _, forbid := range removed {
		if slices.Contains(ag, forbid) {
			t.Fatalf("admin unexpectedly granted %s", forbid)
		}
	}
}

func TestRoutesRegistration(t *testing.T) {
	a := &app{}
	h := a.routes()
	if h == nil {
		t.Fatal("expected non-nil router")
	}
	for _, tc := range []struct {
		method, path string
		want         int
	}{
		{"GET", "/api/announcements", 404},
		{"GET", "/api/support", 404},
		{"GET", "/api/manage/invite-codes", 405},
		{"POST", "/api/manage/invite-codes/generate", 404},
		{"POST", "/api/manage/announcements/batch-delete", 404},
		{"POST", "/api/manage/tickets/reply", 404},
		{"POST", "/api/support/tickets", 404},
	} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(tc.method, testBase+tc.path, nil))
		if w.Code != tc.want {
			t.Fatalf("%s %s = %d, want %d", tc.method, tc.path, w.Code, tc.want)
		}
	}
}

func assertPanicProblem(t *testing.T, wantStatus int, fn func()) {
	t.Helper()
	defer func() {
		r := recover()
		if r == nil {
			t.Fatalf("expected panic problem %d, got none", wantStatus)
		}
		p, ok := r.(problem)
		if !ok {
			t.Fatalf("expected problem panic, got %T: %v", r, r)
		}
		if p.status != wantStatus {
			t.Fatalf("got panic status %d, want %d (%s)", p.status, wantStatus, p.message)
		}
	}()
	fn()
}

func TestHelpersAndValidation(t *testing.T) {
	ids := parseIDs([]int{3, 1, 3, 2}, 5, "bad count")
	if !slices.Equal(ids, []int64{3, 1, 2}) {
		t.Fatalf("parseIDs dedup failed: %v", ids)
	}
	assertPanicProblem(t, 400, func() { parseIDs([]int{0, 1}, 5, "bad count") })
	assertPanicProblem(t, 400, func() { parseIDs([]int{1, 2, 3}, 2, "bad count") })

	strs := parseUniqueStrings([]string{" a ", "b", "a"}, 5, "empty", "count")
	if !slices.Equal(strs, []string{"a", "b"}) {
		t.Fatalf("parseUniqueStrings failed: %v", strs)
	}
	assertPanicProblem(t, 400, func() { parseUniqueStrings([]string{" "}, 5, "empty", "count") })
	assertPanicProblem(t, 400, func() { parseUniqueStrings([]string{"a", "b"}, 1, "empty", "count") })

	sqlExpr := activeProjectSQL("p.", "$4")
	if !strings.Contains(sqlExpr, "p.data->>'Disabled'") || !strings.Contains(sqlExpr, ">$4") {
		t.Fatalf("unexpected activeProjectSQL: %s", sqlExpr)
	}
}

func TestTrustedProxyAndCacheHeaders(t *testing.T) {
	r := httptest.NewRequest("GET", testBase+"/api/state", nil)
	r.RemoteAddr = "10.0.0.5:4321"
	r.Header.Set("X-Real-IP", "203.0.113.9")

	t.Setenv("TRUSTED_PROXY", "")
	if trustedProxy(r) || ipOf(r) != "10.0.0.5" {
		t.Fatalf("untrusted proxy accepted: %v / %s", trustedProxy(r), ipOf(r))
	}

	t.Setenv("TRUSTED_PROXY", "10.0.0.5")
	if !trustedProxy(r) || ipOf(r) != "203.0.113.9" {
		t.Fatalf("trusted proxy failed: %v / %s", trustedProxy(r), ipOf(r))
	}

	h := (&app{}).routes()
	for _, path := range []string{"/web/style.css", "/web/theme.js", "/favicon.ico"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", testBase+path, nil))
		if w.Code != 200 || w.Header().Get("Cache-Control") != "public, max-age=300" {
			t.Fatalf("%s cache header = %q (code %d)", path, w.Header().Get("Cache-Control"), w.Code)
		}
	}

	apiW := httptest.NewRecorder()
	h.ServeHTTP(apiW, httptest.NewRequest("GET", testBase+"/api/state", nil))
	if apiW.Header().Get("Cache-Control") != "no-store" {
		t.Fatalf("/api/state cache header = %q, want no-store", apiW.Header().Get("Cache-Control"))
	}
}

func TestGeoNormalizeAndSpecificity(t *testing.T) {
	if p, c := normalizeGeo("中国", "北京市", ""); p != "北京" || c != "北京" {
		t.Fatalf("normalizeGeo municipality = (%q, %q)", p, c)
	}
	if p, c := normalizeGeo("中国", "广西壮族自治区", "南宁市"); p != "广西" || c != "南宁" {
		t.Fatalf("normalizeGeo autonomous region = (%q, %q)", p, c)
	}
	if p, c := normalizeGeo("日本", "", ""); p != "日本" || c != "日本" {
		t.Fatalf("normalizeGeo foreign = (%q, %q)", p, c)
	}
	if p, c := normalizeGeo("中国", "", ""); p != "" || c != "" {
		t.Fatalf("normalizeGeo empty china = (%q, %q)", p, c)
	}
	// 202.96.199.10 falls inside both 202.96.128.0/17 (Guangzhou) and 202.96.199.0/24 (Shanghai).
	if p, c := lookupBuiltinGeo(net.ParseIP("202.96.199.10").To4()); p != "上海" || c != "上海" {
		t.Fatalf("overlapping CIDR specificity = (%q, %q), want (上海, 上海)", p, c)
	}
	// 119.29.29.29 is /24 (Shenzhen) inside 119.0.0.0/8 space; verify 202.96.209.5 also hits /24 (Shanghai) over /17 (Guangzhou).
	if p, c := lookupBuiltinGeo(net.ParseIP("202.96.209.5").To4()); p != "上海" || c != "上海" {
		t.Fatalf("overlapping CIDR /24 specificity = (%q, %q), want (上海, 上海)", p, c)
	}
	if p, c := lookupBuiltinGeo(net.ParseIP("202.96.130.5").To4()); p != "广东" || c != "广州" {
		t.Fatalf("broader CIDR fallback = (%q, %q), want (广东, 广州)", p, c)
	}
}

func TestThrottleIsolationAndHealthzGzip(t *testing.T) {
	now := time.Unix(1700000000, 0)
	a := &app{now: func() time.Time { return now }}
	reqA := httptest.NewRequest("POST", testBase+"/api/auth/login", nil)
	reqA.RemoteAddr = "198.51.100.10:1234"
	reqB := httptest.NewRequest("POST", testBase+"/api/auth/login", nil)
	reqB.RemoteAddr = "198.51.100.20:1234"

	qA := &request{app: a, r: reqA, nowTime: now}
	qA.throttle("login", 2)
	qA.throttle("login", 2)
	assertPanicProblem(t, 429, func() { qA.throttle("login", 2) })

	// Independent IP still allowed
	qB := &request{app: a, r: reqB, nowTime: now}
	qB.throttle("login", 2)

	// After 300s window expires, IP A resets cleanly
	qALater := &request{app: a, r: reqA, nowTime: now.Add(301 * time.Second)}
	qALater.throttle("login", 2)

	// healthz endpoint & reserved slug
	if !slices.Contains(reservedSlugs, "healthz") {
		t.Fatal("healthz must be reserved")
	}
	h := a.routes()
	hw := httptest.NewRecorder()
	h.ServeHTTP(hw, httptest.NewRequest("GET", testBase+"/healthz", nil))
	if hw.Code != 200 || !strings.Contains(hw.Body.String(), `"status":"ok"`) {
		t.Fatalf("/healthz = %d %s", hw.Code, hw.Body.String())
	}

	// Gzip compression for CSS when Accept-Encoding includes gzip
	cssReq := httptest.NewRequest("GET", testBase+"/web/style.css", nil)
	cssReq.Header.Set("Accept-Encoding", "gzip")
	cssW := httptest.NewRecorder()
	h.ServeHTTP(cssW, cssReq)
	if cssW.Code != 200 || cssW.Header().Get("Content-Encoding") != "gzip" {
		t.Fatalf("expected gzip response for /web/style.css, got code=%d enc=%q", cssW.Code, cssW.Header().Get("Content-Encoding"))
	}
	gr, err := gzip.NewReader(cssW.Body)
	if err != nil {
		t.Fatal(err)
	}
	raw, err := io.ReadAll(gr)
	_ = gr.Close()
	if err != nil || !strings.Contains(string(raw), "--accent") {
		t.Fatalf("decompressed CSS invalid: err=%v len=%d", err, len(raw))
	}
}

func TestLinkQuotaAndMaxVisits(t *testing.T) {
	f := setup(t)
	teamID := parsed[struct{ ID int }](t, f.scoped("groups:create").call("POST", "/api/manage/team", object{
		"Team": Team{Name: "限额组", Modules: "short,channel", LinkQuota: 2, MaxVisits: 3},
	}, 200)).ID
	f.call("POST", "/api/manage/user", object{
		"User": User{Name: "limited", Email: "limited@example.org", Team: teamID}, "Password": pass,
	}, 200)
	m := &fixture{app: f.app, t: t, handler: f.handler}
	loginRes := m.call("POST", "/api/auth/login", object{"Name": "limited", "Password": pass}, 200)
	m.auth = loginRes.Result().Cookies()[0]

	// Exceeding MaxVisits fails
	bad := sample("short")
	bad.Limit = 5
	m.call("POST", "/api/projects", bad, 400)

	// Limit=0 auto-fills to MaxVisits (3)
	p1 := sample("short")
	p1.Limit = 0
	p1 = m.create(p1)
	if p1.Limit != 3 {
		t.Fatalf("expected Limit auto-filled to 3, got %d", p1.Limit)
	}

	// Batch creating 2 projects when only 1 slot left fails atomically
	m.call("POST", "/api/batch", []Project{sample("short"), sample("short")}, 400)

	// 2nd project succeeds, 3rd fails due to LinkQuota=2
	p2 := sample("channel")
	p2.Limit = 2
	m.create(p2)
	m.call("POST", "/api/projects", sample("short"), 400)

	// Lowering team MaxVisits to 1 immediately caps existing p1 (whose Limit=3) at runtime
	f.call("POST", "/api/manage/team", object{
		"Team": Team{ID: teamID, Name: "限额组", Modules: "short,channel", LinkQuota: 2, MaxVisits: 1},
	}, 200)
	m.call("GET", "/s/"+p1.Slug, nil, 302)
	m.call("GET", "/s/"+p1.Slug, nil, 410)
}

func TestAnalyticsAndVisitsLog(t *testing.T) {
	f := setup(t)
	t.Setenv("TRUSTED_PROXY", "127.0.0.1")
	p := f.create(sample("short"))

	for _, tc := range []struct {
		ua, prov, city string
	}{
		{"Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) MicroMessenger/8.0", "广东省", "深圳市"},
		{"Mozilla/5.0 (Linux; Android 14) kuaishou/11.0", "浙江省", "杭州市"},
	} {
		req := httptest.NewRequest("GET", testBase+"/s/"+p.Slug+"?utm_source=test", nil)
		req.RemoteAddr = "127.0.0.1:44000"
		req.Header.Set("User-Agent", tc.ua)
		req.Header.Set("X-Geo-Province", tc.prov)
		req.Header.Set("X-Geo-City", tc.city)
		w := httptest.NewRecorder()
		f.handler.ServeHTTP(w, req)
		if w.Code != 302 {
			t.Fatalf("visit returned %d", w.Code)
		}
	}

	stats := parsed[struct {
		Days      []object
		Hours     []int
		Devices   []StatItem
		Platforms []StatItem
		Provinces []StatItem
		Cities    []CityStat
		Summary   map[string]int
	}](t, f.call("GET", "/api/stats?days=30", nil, 200))

	if len(stats.Days) != 30 || len(stats.Hours) != 24 {
		t.Fatalf("unexpected days/hours length: %d / %d", len(stats.Days), len(stats.Hours))
	}
	if stats.Summary["TotalHits"] != 2 || len(stats.Devices) != 2 || len(stats.Provinces) != 2 {
		t.Fatalf("unexpected analytics summary: %+v", stats)
	}

	logs := parsed[struct {
		Items []VisitLog
		Total int
	}](t, f.call("GET", "/api/visits?province=广东&device=iOS", nil, 200))
	if logs.Total != 1 || len(logs.Items) != 1 || logs.Items[0].Province != "广东" || logs.Items[0].App != "wechat" {
		t.Fatalf("unexpected filtered visits: %+v", logs)
	}
}

func TestSuperAdminInspectAndBatchDelete(t *testing.T) {
	f := setup(t)
	m := f.member("auditmember")
	p1 := m.create(sample("short"))
	p2 := m.create(sample("short"))
	m.call("GET", "/s/"+p1.Slug, nil, 302)

	// Member cannot access admin scope or inspect
	m.call("GET", "/api/stats?scope=all", nil, 403)
	m.call("GET", "/api/manage/user/1", nil, 403)

	// Admin manage UserStats & inspectUser
	mg := parsed[struct {
		Users     []User
		UserStats map[string]map[string]int
	}](t, f.call("GET", "/api/manage", nil, 200))
	if len(mg.Users) < 2 {
		t.Fatalf("expected >= 2 users")
	}
	var memberID int
	for _, u := range mg.Users {
		if !u.Admin {
			memberID = u.ID
		}
	}
	if mg.UserStats[strconv.Itoa(memberID)]["Projects"] != 2 {
		t.Fatalf("expected UserStats Projects=2, got %+v", mg.UserStats[strconv.Itoa(memberID)])
	}
	inspected := parsed[struct {
		User     User
		Projects []Project
		Visits   []VisitLog
	}](t, f.call("GET", "/api/manage/user/"+strconv.Itoa(memberID), nil, 200))
	if len(inspected.Projects) != 2 || len(inspected.Visits) != 1 {
		t.Fatalf("unexpected inspect output: projects=%d visits=%d", len(inspected.Projects), len(inspected.Visits))
	}

	// Admin global stats
	globalStats := parsed[struct{ Summary map[string]int }](t, f.call("GET", "/api/stats?scope=all", nil, 200))
	if globalStats.Summary["TotalHits"] != 1 || globalStats.Summary["TotalUsers"] < 2 {
		t.Fatalf("unexpected global stats: %+v", globalStats.Summary)
	}

	// Batch delete member's own projects
	delProj := parsed[struct{ Deleted int }](t, m.call("POST", "/api/projects/batch-delete", object{
		"Slugs": []string{p1.Slug, p2.Slug},
	}, 200))
	if delProj.Deleted != 2 {
		t.Fatalf("expected 2 deleted projects, got %d", delProj.Deleted)
	}

	// Batch delete users refuses admin and deletes member
	f.call("POST", "/api/manage/users/batch-delete", object{"IDs": []int{1}}, 400)
	delUser := parsed[struct{ Deleted int }](t, f.call("POST", "/api/manage/users/batch-delete", object{"IDs": []int{memberID}}, 200))
	if delUser.Deleted != 1 {
		t.Fatalf("expected 1 deleted user, got %d", delUser.Deleted)
	}
}

func TestChooseTargetsTabs(t *testing.T) {
	baseTargets := []Target{
		{ID: "wx1", Group: "微信", Label: "微信1", Limit: 1, Hits: 1},
		{ID: "wx2", Group: "微信", Label: "微信2", Limit: 5, Hits: 0},
		{ID: "ali1", Group: "支付宝", Label: "支付宝1", Limit: 5, Hits: 0},
		{ID: "ali2", Group: "支付宝", Label: "支付宝2", Limit: 5, Hits: 0},
	}

	// Sequence mode skips exhausted target in group 1 and preserves group order.
	items, ok, repeat := chooseTargets(Project{Tabs: true, Mode: "sequence", Targets: baseTargets}, "iOS", "")
	if !ok || repeat || len(items) != 2 || items[0].ID != "wx2" || items[1].ID != "ali1" {
		t.Fatalf("sequence tabs got (%+v, ok=%v, repeat=%v)", items, ok, repeat)
	}

	// Round mode rotates within each group based on cursor.
	roundTargets := []Target{
		{ID: "wx1", Group: "微信", Label: "微信1"},
		{ID: "wx2", Group: "微信", Label: "微信2"},
		{ID: "ali1", Group: "支付宝", Label: "支付宝1"},
		{ID: "ali2", Group: "支付宝", Label: "支付宝2"},
	}
	items, ok, repeat = chooseTargets(Project{Tabs: true, Mode: "round", cursor: 1, Targets: roundTargets}, "Android", "")
	if !ok || repeat || len(items) != 2 || items[0].ID != "wx2" || items[1].ID != "ali2" {
		t.Fatalf("round tabs got (%+v, ok=%v, repeat=%v)", items, ok, repeat)
	}

	// Device mode prefers device-specific target per group and falls back to generic.
	devTargets := []Target{
		{ID: "wx_gen", Group: "微信", Device: ""},
		{ID: "wx_ios", Group: "微信", Device: "iOS"},
		{ID: "ali_gen", Group: "支付宝", Device: ""},
		{ID: "ali_and", Group: "支付宝", Device: "Android"},
	}
	items, ok, _ = chooseTargets(Project{Tabs: true, Mode: "device", Targets: devTargets}, "iOS", "")
	if !ok || len(items) != 2 || items[0].ID != "wx_ios" || items[1].ID != "ali_gen" {
		t.Fatalf("device tabs got %+v, ok=%v", items, ok)
	}

	// One group exhausted skips only that group.
	partial := []Target{
		{ID: "wx1", Group: "微信", Disabled: true},
		{ID: "ali1", Group: "支付宝"},
	}
	items, ok, _ = chooseTargets(Project{Tabs: true, Mode: "sequence", Targets: partial}, "iOS", "")
	if !ok || len(items) != 1 || items[0].ID != "ali1" {
		t.Fatalf("partial group tabs got %+v, ok=%v", items, ok)
	}

	// All groups exhausted returns !ok.
	exhausted := []Target{
		{ID: "wx1", Group: "微信", Disabled: true},
		{ID: "ali1", Group: "支付宝", Limit: 1, Hits: 1},
	}
	if items, ok, _ = chooseTargets(Project{Tabs: true, Mode: "sequence", Targets: exhausted}, "iOS", ""); ok || len(items) != 0 {
		t.Fatalf("expected exhausted tabs to return !ok, got %+v, ok=%v", items, ok)
	}

	// Full sticky hit reuses all targets with repeat=true.
	items, ok, repeat = chooseTargets(Project{Tabs: true, Mode: "sequence", Targets: roundTargets}, "iOS", "wx2,ali2")
	if !ok || !repeat || len(items) != 2 || items[0].ID != "wx2" || items[1].ID != "ali2" {
		t.Fatalf("full sticky got (%+v, ok=%v, repeat=%v)", items, ok, repeat)
	}

	// Partial sticky invalidation reassigns disabled group and returns repeat=false.
	partialSticky := []Target{
		{ID: "wx1", Group: "微信", Disabled: true},
		{ID: "wx2", Group: "微信"},
		{ID: "ali1", Group: "支付宝"},
		{ID: "ali2", Group: "支付宝"},
	}
	items, ok, repeat = chooseTargets(Project{Tabs: true, Mode: "sequence", Targets: partialSticky}, "iOS", "wx1,ali2")
	if !ok || repeat || len(items) != 2 || items[0].ID != "wx2" || items[1].ID != "ali2" {
		t.Fatalf("partial sticky got (%+v, ok=%v, repeat=%v)", items, ok, repeat)
	}
}

func TestRenderTabbedLanding(t *testing.T) {
	items := []Target{
		{ID: "t1", Group: "微信", Label: "微信收款", Image: "data:image/png;base64,AAAA"},
		{ID: "t2", Group: "支付宝", Label: "支付宝收款", Image: "data:image/png;base64,BBBB"},
	}

	w := httptest.NewRecorder()
	render(w, 200, object{
		"P":     Project{Slug: "pay", Kind: "group", Title: "收款码", Mode: "sequence", Tabs: true},
		"Items": items,
		"Cover": items[0].Image,
	})
	html := w.Body.String()
	for _, want := range []string{
		`class="tab-bar"`,
		`role="tablist"`,
		`class="tab-btn active"`,
		`aria-selected="true" tabindex="0" aria-controls="panel-t1" id="tab-t1" data-tab="t1">微信</button>`,
		`aria-selected="false" tabindex="-1" aria-controls="panel-t2" id="tab-t2" data-tab="t2">支付宝</button>`,
		`class="sequence tabbed" id="slides"`,
		`<article data-id="t1" id="panel-t1" role="tabpanel" aria-labelledby="tab-t1">`,
		`<article data-id="t2" id="panel-t2" role="tabpanel" aria-labelledby="tab-t2" hidden>`,
	} {
		if !strings.Contains(html, want) {
			t.Fatalf("tabbed landing html missing %q\n%s", want, html)
		}
	}

	wPlain := httptest.NewRecorder()
	render(wPlain, 200, object{
		"P":     Project{Slug: "plain", Kind: "group", Title: "普通群码", Mode: "sequence", Tabs: false},
		"Items": items[:1],
		"Cover": items[0].Image,
	})
	plainHTML := wPlain.Body.String()
	if strings.Contains(plainHTML, `class="tab-bar"`) || strings.Contains(plainHTML, `role="tablist"`) {
		t.Fatalf("non-tabbed landing unexpectedly rendered tab-bar:\n%s", plainHTML)
	}
}

func TestMCPTabsMapping(t *testing.T) {
	in := mcpProjectInput{
		Kind:  "group",
		Title: "双端收款",
		Tabs:  true,
		Targets: []mcpTargetInput{
			{Label: "微信", Group: "微信", URL: "https://example.org/wx"},
			{Label: "支付宝", Group: "支付宝", URL: "https://example.org/ali"},
		},
	}
	p := in.toProject()
	if !p.Tabs || len(p.Targets) != 2 || p.Targets[0].Group != "微信" || p.Targets[1].Group != "支付宝" {
		t.Fatalf("unexpected mcpProjectInput.toProject(): %+v", p)
	}
	props := projectPropsSchema(true, true, false)
	if _, ok := props["tabs"]; !ok {
		t.Fatalf("projectPropsSchema missing tabs property")
	}
	tProps := targetArraySchema()["items"].(map[string]any)["properties"].(map[string]any)
	if _, ok := tProps["group"]; !ok {
		t.Fatalf("targetArraySchema missing group property")
	}
}

func TestGroupedTabsFlow(t *testing.T) {
	f := setup(t)

	// Validation rejects tabs on non-group/service kinds and missing/too-long group names.
	for _, kind := range []string{"short", "channel"} {
		bad := sample(kind)
		bad.Tabs = true
		bad.Targets[0].Group = "微信"
		bad.Targets[1].Group = "支付宝"
		f.call("POST", "/api/projects", bad, 400)
	}
	emptyGroup := sample("group")
	emptyGroup.Tabs = true
	emptyGroup.Targets[0].Group = "微信"
	f.call("POST", "/api/projects", emptyGroup, 400)

	tooLongGroup := sample("group")
	tooLongGroup.Tabs = true
	tooLongGroup.Targets[0].Group = strings.Repeat("微", 41)
	tooLongGroup.Targets[1].Group = "支付宝"
	f.call("POST", "/api/projects", tooLongGroup, 400)

	// Create tabbed group project with sequence + sticky.
	p := f.create(Project{
		Kind:   "group",
		Title:  "收款二合一",
		Mode:   "sequence",
		Tabs:   true,
		Sticky: true,
		Targets: []Target{
			{Label: "微信1", Group: "微信", URL: "https://example.org/wx1", Limit: 1},
			{Label: "微信2", Group: "微信", URL: "https://example.org/wx2"},
			{Label: "支付宝1", Group: "支付宝", URL: "https://example.org/ali1"},
		},
	})
	wx1, wx2, ali1 := p.Targets[0].ID, p.Targets[1].ID, p.Targets[2].ID

	// Alipay UA does NOT auto-switch to Alipay tab; first tab ("微信") remains active.
	aliClient := *f
	aliClient.auth = nil
	aliClient.agent = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) AlipayClient/10.5.0"
	res := aliClient.raw("GET", "/s/"+p.Slug, nil, "")
	if res.Code != 200 {
		t.Fatalf("alipay visit status=%d body=%s", res.Code, res.Body.String())
	}
	html := res.Body.String()
	if !strings.Contains(html, `id="tab-`+wx1+`" data-tab="`+wx1+`">微信</button>`) ||
		!strings.Contains(html, `class="tab-btn active" role="tab" aria-selected="true" tabindex="0" aria-controls="panel-`+wx1+`"`) ||
		!strings.Contains(html, `<article data-id="`+ali1+`" id="panel-`+ali1+`" role="tabpanel" aria-labelledby="tab-`+ali1+`" hidden>`) {
		t.Fatalf("expected first tab active without UA auto-positioning:\n%s", html)
	}

	// Extract receipt and report press event on the second tab (支付宝1).
	marker := `data-receipt="`
	idx := strings.Index(html, marker)
	if idx < 0 {
		t.Fatalf("missing receipt in landing html")
	}
	rest := html[idx+len(marker):]
	receipt := rest[:strings.IndexByte(rest, '"')]
	aliClient.call("POST", "/event/"+receipt, object{"Action": "press", "Target": ali1}, 200)

	got := f.get(p.Slug)
	if got.Hits != 1 || got.Targets[0].Hits != 1 || got.Targets[2].Hits != 1 || got.Targets[2].Actions != 1 {
		t.Fatalf("unexpected stats after first visit + tab2 event: %+v", got)
	}

	// Repeat sticky visit with the visitor cookie keeps wx1 & ali1 without incrementing hits.
	cookies := res.Result().Cookies()
	if len(cookies) == 0 {
		t.Fatalf("expected visitor sticky cookie")
	}
	reqRepeat := httptest.NewRequest("GET", testBase+"/s/"+p.Slug, nil)
	reqRepeat.RemoteAddr = "127.0.0.1:33220"
	reqRepeat.Header.Set("User-Agent", "MicroMessenger/8.0.40")
	reqRepeat.AddCookie(cookies[0])
	wRepeat := httptest.NewRecorder()
	f.handler.ServeHTTP(wRepeat, reqRepeat)
	if wRepeat.Code != 200 || !strings.Contains(wRepeat.Body.String(), `data-tab="`+wx1+`"`) {
		t.Fatalf("expected sticky repeat to keep wx1, got %d", wRepeat.Code)
	}
	if afterSticky := f.get(p.Slug); afterSticky.Hits != 1 {
		t.Fatalf("expected sticky repeat hits=1, got %d", afterSticky.Hits)
	}

	// A fresh WeChat visitor gets wx2 (since wx1 reached limit=1) and ali1.
	wxClient := *f
	wxClient.auth = nil
	wxClient.agent = "Mozilla/5.0 (iPhone; CPU iPhone OS 17_0) MicroMessenger/8.0.40"
	res2 := wxClient.raw("GET", "/s/"+p.Slug, nil, "")
	if res2.Code != 200 {
		t.Fatalf("second visitor status=%d", res2.Code)
	}
	html2 := res2.Body.String()
	if !strings.Contains(html2, `data-tab="`+wx2+`"`) || !strings.Contains(html2, `data-tab="`+ali1+`"`) {
		t.Fatalf("expected second visitor to get wx2 + ali1:\n%s", html2)
	}

	// Resetting a single target (wx1) removes only wx1 from sticky and keeps ali1 sticky for visitor 1.
	f.call("POST", "/api/projects/"+p.Slug+"/reset", object{"Target": wx1}, 200)
	var stickyTarget string
	check(f.db.QueryRow("SELECT target FROM sticky WHERE slug=$1", p.Slug).Scan(&stickyTarget))
	if stickyTarget != ali1 {
		t.Fatalf("expected sticky target %q after resetting wx1, got %q", ali1, stickyTarget)
	}
}
