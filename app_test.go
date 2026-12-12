package main

import (
	"bytes"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"image"
	"image/jpeg"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"regexp"
	"strings"
	"sync"
	"testing"
	"time"
)

const testBase = "http://127.0.0.1:18742"
const pass = "test-only-secret"

type fixture struct {
	*app
	t           *testing.T
	handler     http.Handler
	databaseURL string
	auth        *http.Cookie
	key, agent  string
}

// Each test owns an empty PostgreSQL schema, even when test processes overlap.
func testDatabase(t *testing.T) string {
	t.Helper()
	raw := os.Getenv("TEST_DATABASE_URL")
	if raw == "" {
		t.Skip("set TEST_DATABASE_URL to run PostgreSQL integration tests")
	}
	u, err := url.Parse(raw)
	if err != nil || (u.Scheme != "postgres" && u.Scheme != "postgresql") {
		t.Fatal("TEST_DATABASE_URL must be a PostgreSQL URL")
	}
	db, err := sql.Open("pgx", raw)
	if err != nil {
		t.Fatal("invalid PostgreSQL test configuration")
	}
	t.Cleanup(func() { db.Close() })
	schema := "ylb_test_" + token(10)
	if _, err = db.Exec("CREATE SCHEMA " + schema); err != nil {
		t.Fatalf("create test schema failed (%T), check connection and permissions", err)
	}
	t.Cleanup(func() {
		if _, err := db.Exec("DROP SCHEMA " + schema + " CASCADE"); err != nil {
			t.Errorf("drop test schema %s: %T", schema, err)
		}
	})
	params := u.Query()
	params.Set("search_path", schema)
	u.RawQuery = params.Encode()
	return u.String()
}

func setup(t *testing.T) *fixture {
	t.Helper()
	for _, k := range []string{"SETUP_TOKEN", "NOTIFY_EMAIL", "NOTIFY_WEBHOOK", "SMTP_ADDR", "WX_APP_ID", "WX_SECRET", "MINI_APP_ID", "MINI_SECRET", "TRUSTED_PROXY"} {
		t.Setenv(k, "")
	}
	path := testDatabase(t)
	a, e := openApp(path, testBase)
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { a.db.Close() })
	f := &fixture{app: a, t: t, handler: a.routes(), databaseURL: path}
	res := f.call("POST", "/api/auth/setup", object{"Name": "admin", "Email": "admin@example.org", "Password": pass}, 200)
	f.auth = res.Result().Cookies()[0]
	return f
}
func (f *fixture) raw(method, path string, b io.Reader, mime string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(method, testBase+path, b)
	req.RemoteAddr = "127.0.0.1:33220"
	req.Header.Set("X-YLB", "1")
	req.Header.Set("Content-Type", mime)
	if f.auth != nil {
		req.AddCookie(f.auth)
	}
	if f.key != "" {
		req.Header.Set("Authorization", "Bearer "+f.key)
	}
	if f.agent != "" {
		req.Header.Set("User-Agent", f.agent)
	}
	w := httptest.NewRecorder()
	f.handler.ServeHTTP(w, req)
	return w
}
func (f *fixture) call(method, path string, data any, want int) *httptest.ResponseRecorder {
	f.t.Helper()
	w := f.raw(method, path, strings.NewReader(encode(data)), "application/json")
	if w.Code != want {
		f.t.Fatalf("%s %s: got %d expected %d: %.190s", method, path, w.Code, want, w.Body.String())
	}
	return w
}
func parsed[T any](t *testing.T, r *httptest.ResponseRecorder) T {
	t.Helper()
	var v T
	if e := json.Unmarshal(r.Body.Bytes(), &v); e != nil {
		t.Fatal(e)
	}
	return v
}
func (f *fixture) create(p Project) Project {
	f.t.Helper()
	return parsed[Project](f.t, f.call("POST", "/api/projects", p, 200))
}
func (f *fixture) edit(p Project) Project {
	f.t.Helper()
	return parsed[Project](f.t, f.call("PUT", "/api/projects/"+p.Slug, p, 200))
}
func (f *fixture) get(slug string) Project {
	f.t.Helper()
	return parsed[struct{ Project Project }](f.t, f.call("GET", "/api/projects/"+slug, nil, 200)).Project
}
func sample(kind string) Project {
	return Project{Kind: kind, Title: "测试项目", Targets: []Target{{URL: "https://example.org/one"}, {URL: "https://example.org/two"}}}
}
func (f *fixture) member(name string) *fixture {
	f.t.Helper()
	invite := parsed[map[string]string](f.t, f.call("POST", "/api/manage/invite", object{}, 200))["Token"]
	other := *f
	other.auth = nil
	data := object{"Name": name, "Email": name + "@example.org", "Password": pass, "Token": invite}
	other.auth = other.call("POST", "/api/auth/register", data, 200).Result().Cookies()[0]
	other.call("POST", "/api/auth/register", data, 400)
	return &other
}

func TestAccountGroupsOwnershipAndQuota(t *testing.T) {
	f := setup(t)
	f.call("POST", "/api/auth/setup", object{}, 400)
	f.call("POST", "/api/manage/team", object{"Team": Team{ID: 1, Name: "成员", Quota: 1, Modules: "group,assets"}}, 200)
	member := f.member("member")
	member.call("GET", "/api/manage", nil, 403)
	member.call("POST", "/api/projects", sample("short"), 403)
	member.call("POST", "/api/keys", Key{Name: "bad"}, 403)
	p := member.create(sample("group"))
	member.call("POST", "/api/projects", sample("group"), 400)
	f.call("GET", "/api/projects/"+p.Slug, nil, 404)
	f.call("DELETE", "/api/projects/"+p.Slug, nil, 404)
	f.call("POST", "/api/manage/user", object{"User": User{ID: 2, Team: 1, Email: "member@example.org", Disabled: true}}, 200)
	member.call("GET", "/api/projects", nil, 401)
	f.call("GET", "/s/"+p.Slug, nil, 410)
	f.call("POST", "/api/manage/delete-user", object{"User": User{ID: 2}}, 200)
	f.call("GET", "/s/"+p.Slug, nil, 404)
}
func TestAPICreateEditListAndQuota(t *testing.T) {
	f := setup(t)
	api := *f
	api.auth = nil
	api.key = parsed[map[string]string](t, f.call("POST", "/api/keys", Key{Name: "automation", Quota: 4, IP: "127.0.0.1"}, 200))["Token"]
	api.call("GET", "/api/manage", nil, 403)
	api.call("POST", "/api/projects", sample("service"), 403)
	p := api.create(sample("short"))
	list := parsed[[]Project](t, f.call("GET", "/api/projects", nil, 200))
	if len(list) != 1 || list[0].Slug != p.Slug || list[0].Today != 0 {
		t.Fatal("missing API-created project")
	}
	p.Targets[0].URL = "https://example.org/updated"
	api.edit(p)
	api.call("PUT", "/api/projects/"+p.Slug, p, 409)
	if f.call("GET", "/s/"+p.Slug, nil, 302).Header().Get("Location") != p.Targets[0].URL {
		t.Fatal("stale link")
	}
	channel := api.create(sample("channel"))
	api.get(channel.Slug)
	api.call("GET", "/api/projects", nil, 429)
	f.call("POST", "/api/keys", Key{ID: digest(api.key)[:16]}, 200)
	api.call("GET", "/api/projects", nil, 401)
}
func (f *fixture) peer() *fixture {
	f.t.Helper()
	a, err := openApp(f.databaseURL, testBase)
	if err != nil {
		f.t.Fatal(err)
	}
	f.t.Cleanup(func() { a.db.Close() })
	other := *f
	other.app, other.handler = a, a.routes()
	return &other
}
func TestThresholdNeverOverAllocates(t *testing.T) {
	f := setup(t)
	p := sample("short")
	p.Targets[0].Limit = 3
	p.Targets[1].Limit = 5
	p = f.create(p)
	const requests = 32
	results := make(chan int, requests)
	servers := []*fixture{f, f.peer()}
	for i := range requests {
		go func() { results <- servers[i%2].raw("GET", "/s/"+p.Slug, nil, "").Code }()
	}
	ok := 0
	for range requests {
		switch <-results {
		case 302:
			ok++
		case 410:
		default:
			t.Fatal("unexpected response")
		}
	}
	p = f.get(p.Slug)
	if ok != 8 || p.Hits != 8 || p.Today != 8 || p.Targets[0].Hits != 3 || p.Targets[1].Hits != 5 {
		t.Fatalf("incorrect allocation %+v", p)
	}
	f.call("POST", "/api/projects/"+p.Slug+"/reset", object{}, 200)
	if f.get(p.Slug).Hits != 0 {
		t.Fatal("reset failed")
	}
}
func TestStickyServiceDisablesAndZeroLimit(t *testing.T) {
	f := setup(t)
	p := sample("service")
	p.Sticky = true
	p.Mode = "round"
	p.Targets[0].Limit = 1
	p = f.create(p)
	visitor := *f
	visitor.auth = nil
	path := "/s/" + p.Slug
	first := visitor.call("GET", path, nil, 200)
	visitor.auth = first.Result().Cookies()[0]
	visitor.call("GET", path, nil, 200)
	if f.get(p.Slug).Hits != 1 {
		t.Fatal("repeat counted")
	}
	p.Targets[0].Disabled = true
	f.edit(p)
	w := visitor.call("GET", path, nil, 200)
	if strings.Contains(w.Body.String(), "/one") || !strings.Contains(w.Body.String(), "/two") {
		t.Fatal("inactive code still shown")
	}
	fresh := *f
	fresh.auth = nil
	for range 3 {
		fresh.call("GET", path, nil, 200)
	}
	if f.get(p.Slug).Targets[1].Hits != 4 {
		t.Fatal("limit 0 should be unlimited")
	}
}
func TestGroupMergeRestrictionsAndReceipt(t *testing.T) {
	f := setup(t)
	dst := f.create(sample("group"))
	src := f.create(Project{Kind: "group", Title: "old", Merge: dst.Slug, Limit: 1})
	res := f.call("GET", "/s/?key="+src.Slug, nil, 200)
	f.call("GET", "/s/"+src.Slug, nil, 410)
	id := regexp.MustCompile(`data-receipt="([a-z0-9]+)"`).FindStringSubmatch(res.Body.String())
	if len(id) != 2 {
		t.Fatal("no receipt")
	}
	for range 2 {
		f.call("POST", "/event/"+id[1], object{"Action": "press", "Target": dst.Targets[0].ID}, 200)
	}
	if f.get(dst.Slug).Actions != 1 || f.get(src.Slug).Hits != 1 {
		t.Fatal("bad merge/event counters")
	}
	dst.Merge = src.Slug
	f.call("PUT", "/api/projects/"+dst.Slug, dst, 400)
	f.call("DELETE", "/api/projects/"+dst.Slug, nil, 400)
}
func TestChannelAndStatistics(t *testing.T) {
	f := setup(t)
	p := sample("channel")
	p.Mode = "device"
	p.Audience = "wechat"
	p.Targets[1].Device = "iOS"
	p = f.create(p)
	f.call("GET", "/s/"+p.Slug, nil, 410)
	f.agent = "iPhone MicroMessenger/8"
	path := "/s/" + p.Slug + "?utm_source=shop"
	if f.call("GET", path, nil, 302).Header().Get("Location") != p.Targets[1].URL {
		t.Fatal("device routing")
	}
	v := f.call("GET", "/api/projects/"+p.Slug, nil, 200).Body.String()
	for _, key := range []string{"iOS", "wechat", "shop", "127.0.0.1"} {
		if !strings.Contains(v, key) {
			t.Fatal(key)
		}
	}
	stats := parsed[struct {
		Days []struct{ Hits, Visitors int }
	}](t, f.call("GET", "/api/stats", nil, 200))
	if len(stats.Days) != 30 || stats.Days[29].Hits != 1 || stats.Days[29].Visitors != 1 {
		t.Fatal("stats")
	}
	p.Blocked = []string{"127.0.0.1"}
	f.edit(p)
	f.call("GET", path, nil, 403)
}
func TestShortDomainsRotationAndBatch(t *testing.T) {
	f := setup(t)
	s := Settings{Domains: []string{"https://one.example", "https://two.example", "https://three.example"}, BuyURL: "https://buy.example"}
	f.call("POST", "/api/manage/settings", object{"Settings": s}, 200)
	p := sample("short")
	p.Domain = s.Domains[0]
	p.Entry = s.Domains[1]
	p.Landing = s.Domains[2]
	p.Mode = "round"
	p = f.create(p)
	if !strings.HasPrefix(p.URL, p.Domain) {
		t.Fatal("short domain")
	}
	for i := range 4 {
		path := "/s/" + p.Slug + "?utm_source=mail"
		for _, prefix := range []string{p.Entry, p.Landing} {
			loc := f.call("GET", path, nil, 302).Header().Get("Location")
			if !strings.HasPrefix(loc, prefix) || !strings.Contains(loc, "utm_source=mail") {
				t.Fatal(loc)
			}
			path = strings.TrimPrefix(loc, prefix)
		}
		if f.call("GET", path, nil, 302).Header().Get("Location") != p.Targets[i%2].URL {
			t.Fatal("rotation")
		}
	}
	if f.get(p.Slug).Hits != 4 {
		t.Fatal("intermediate hops counted")
	}
	f.call("POST", "/api/manage/settings", object{"Settings": Settings{}}, 400)
	batch := sample("short")
	batch.Slug = "batch"
	f.call("POST", "/api/batch", []Project{batch, batch}, 409)
	f.call("GET", "/api/projects/batch", nil, 404)
	f.call("POST", "/api/batch", []Project{batch, sample("short")}, 200)
}
func TestLandingTemplatesCarouselAndReset(t *testing.T) {
	f := setup(t)
	for _, kind := range []string{"shop", "external", "collection", "frame", "share"} {
		t.Run(kind, func(t *testing.T) {
			p := sample(kind)
			p.Title = "a <b> & c"
			p.Note = "description"
			if kind == "shop" || kind == "collection" {
				p.Mode = "carousel"
				p.Targets[1].Copy = "coupon"
			}
			if kind == "external" {
				p.Targets[0].URL = "weixin://dl/business/?t=sample"
			}
			p = f.create(p)
			html := f.call("GET", "/s/"+p.Slug, nil, 200).Body.String()
			if !strings.Contains(html, "a &lt;b&gt; &amp; c") || strings.Contains(html, "ZgotmplZ") {
				t.Fatal("incorrect template rendering")
			}
			if kind == "frame" && !strings.Contains(html, "<iframe") {
				t.Fatal("frame missing")
			}
			if p.Mode == "carousel" {
				if !strings.Contains(html, "coupon") {
					t.Fatal("missing slide")
				}
				f.call("POST", "/api/projects/"+p.Slug+"/reset", object{"Target": p.Targets[0].ID}, 200)
				x := f.get(p.Slug)
				if x.Hits != 1 || x.Targets[0].Hits != 0 || x.Targets[1].Hits != 1 {
					t.Fatal("sibling counter lost")
				}
			}
		})
	}
}
func TestStockConcurrencyAndReusedName(t *testing.T) {
	f := setup(t)
	m := f.member("newuser")
	p := f.create(Project{Kind: "codes", Title: "优惠券"})
	path := "/api/projects/" + p.Slug + "/"
	f.call("POST", path+"import", object{"CSV": "first\nsecond\nfirst\nthird"}, 200)
	if f.get(p.Slug).Remaining != 3 {
		t.Fatal("dedup")
	}
	claim := "/claim/" + p.Slug
	var wg sync.WaitGroup
	servers := []*fixture{m, m.peer()}
	for i := range 12 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			w := servers[i%2].raw("POST", claim, nil, "")
			if w.Code != 200 || !strings.Contains(w.Body.String(), "first") {
				t.Errorf("duplicate allocation %d", w.Code)
			}
		}()
	}
	wg.Wait()
	if f.get(p.Slug).Remaining != 2 {
		t.Fatal("incorrect stock")
	}
	f.call("POST", "/api/manage/delete-user", object{"User": User{ID: 2}}, 200)
	m = f.member("newuser")
	if !strings.Contains(m.call("POST", claim, nil, 200).Body.String(), "second") {
		t.Fatal("identity reused")
	}
	f.call("POST", path+"clear-stock", object{}, 200)
	f.call("POST", claim, nil, 409)
}
func TestUploadTypesDomainAndReferences(t *testing.T) {
	f := setup(t)
	var img bytes.Buffer
	if err := jpeg.Encode(&img, image.NewRGBA(image.Rect(0, 0, 2, 2)), nil); err != nil {
		t.Fatal(err)
	}
	upload := func(name string, data []byte) *httptest.ResponseRecorder {
		var buf bytes.Buffer
		mw := multipart.NewWriter(&buf)
		file, err := mw.CreateFormFile("image", name)
		if err != nil {
			t.Fatal(err)
		}
		_, _ = file.Write(data)
		_ = mw.Close()
		return f.raw("POST", "/api/assets", &buf, mw.FormDataContentType())
	}
	if upload("bad.JPG", []byte("no")).Code != 400 || upload("bad.jpg", img.Bytes()[:30]).Code != 400 {
		t.Fatal("bad image accepted")
	}
	a := parsed[[]Asset](t, upload("活动.JPG", img.Bytes()))[0]
	if !bytes.Equal(f.call("GET", a.Path, nil, 200).Body.Bytes(), img.Bytes()) {
		t.Fatal("image changed")
	}
	p := f.create(Project{Kind: "group", Title: "图", Cover: a.Path, Targets: []Target{{Image: a.URL}, {Image: a.Path}}})
	bad := p
	bad.Cover = "/media/" + token(16)
	f.call("PUT", "/api/projects/"+p.Slug, bad, 400)
	f.call("POST", "/api/manage/settings", object{"Settings": Settings{ImageBase: "https://img.example"}}, 200)
	if !strings.Contains(f.call("GET", "/s/"+p.Slug, nil, 200).Body.String(), "https://img.example"+a.Path) {
		t.Fatal("image origin ignored")
	}
	f.call("DELETE", "/api/assets/"+a.ID, nil, 400)
	f.call("DELETE", "/api/projects/"+p.Slug, nil, 200)
	f.call("DELETE", "/api/assets/"+a.ID, nil, 200)
}
func TestRecoveryFailureSingleUseAndExpiry(t *testing.T) {
	f := setup(t)
	forgot := func(status int) { f.call("POST", "/api/auth/forgot", object{"Email": "admin@example.org"}, status) }
	forgot(503)
	t.Setenv("SMTP_ADDR", "mail.invalid:587")
	var tok string
	f.mail = func(_, _, msg string) error {
		_, tok, _ = strings.Cut(msg, "#reset/")
		return errors.New("not accepted")
	}
	forgot(502)
	reset := func(status int) {
		f.call("POST", "/api/auth/reset", object{"Token": tok, "Password": "updated-test-password"}, status)
	}
	reset(400)
	now := time.Now()
	f.now = func() time.Time { return now }
	f.mail = func(_, _, msg string) error { _, tok, _ = strings.Cut(msg, "#reset/"); return nil }
	forgot(200)
	now = now.Add(16 * time.Minute)
	reset(400)
	forgot(200)
	reset(200)
	reset(400)
	f.call("GET", "/api/projects", nil, 401)
	f.call("POST", "/api/auth/login", object{"Name": "admin", "Password": "updated-test-password"}, 200)
}

type transport func(*http.Request) (*http.Response, error)

func (fn transport) RoundTrip(r *http.Request) (*http.Response, error) { return fn(r) }
func TestWeChatSignatureAndMiniProgram(t *testing.T) {
	if signWX("ticket", "123", 1700000000, "https://example.org/s/abc?z=1&a=a%2Fb#fragment") != "32039c364c3636b14a44137d7768828ea40be421" {
		t.Fatal("signature vector")
	}
	f := setup(t)
	for _, k := range []string{"WX_APP_ID", "WX_SECRET", "MINI_APP_ID", "MINI_SECRET"} {
		t.Setenv(k, "test")
	}
	old := client
	t.Cleanup(func() { client = old })
	calls := 0
	client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		calls++
		data := map[string]string{"/cgi-bin/token": `{"access_token":"fake","expires_in":7200}`, "/cgi-bin/ticket/getticket": `{"ticket":"ticket","expires_in":7200}`, "/sns/jscode2session": `{"openid":"customer"}`}[r.URL.Path]
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data)), Header: http.Header{}}, nil
	})}
	p := f.create(sample("share"))
	raw := p.URL + "?from=1&key=a%2Fb"
	for range 2 {
		v := parsed[struct {
			NonceStr, Signature string
			Timestamp           int64
		}](t, f.call("GET", "/api/wx/"+p.Slug+"?url="+url.QueryEscape(raw+"#unused"), nil, 200))
		if v.Signature != signWX("ticket", v.NonceStr, v.Timestamp, raw) {
			t.Fatal("canonical URL mismatch")
		}
	}
	for _, path := range []string{"/s/?key=", "/s/index.php?key="} {
		raw := testBase + path + p.Slug + "&from=legacy"
		endpoint := "/api/wx/" + p.Slug + "?url="
		f.call("GET", endpoint+url.QueryEscape(raw), nil, 200)
		f.call("GET", endpoint+url.QueryEscape(testBase+path+"other"), nil, 400)
	}
	if calls != 2 {
		t.Fatal("ticket not cached")
	}
	f.call("GET", "/api/wx/"+p.Slug+"?url="+url.QueryEscape("https://other.example/s/"+p.Slug), nil, 400)
	external := f.create(sample("external"))
	signPath := "/api/wx/" + external.Slug + "?url=" + url.QueryEscape(external.URL)
	f.call("GET", signPath, nil, 200)
	external.Expires = f.now().Unix() - 60
	f.edit(external)
	f.call("GET", signPath, nil, 410)
	codes := f.create(Project{Kind: "codes", Title: "mini"})
	f.call("POST", "/api/projects/"+codes.Slug+"/import", object{"CSV": "one\ntwo"}, 200)
	f.auth = nil
	for n := range 2 {
		f.call("POST", "/api/mini/"+codes.Slug, object{"Code": fmt.Sprint(n)}, 200)
	}
	var remaining int
	if err := f.db.QueryRow("SELECT count(*) FROM stock WHERE identity IS NULL").Scan(&remaining); err != nil || remaining != 1 {
		t.Fatal("mini dedup", err)
	}
}
func TestPersistenceAndExpiry(t *testing.T) {
	f := setup(t)
	p := sample("short")
	p.Expires = f.now().Unix() + 60
	p = f.create(p)
	f.call("GET", "/s/"+p.Slug, nil, 302)
	if e := f.db.Close(); e != nil {
		t.Fatal(e)
	}
	a, e := openApp(f.databaseURL, testBase)
	if e != nil {
		t.Fatal(e)
	}
	defer a.db.Close()
	f.app = a
	f.handler = a.routes()
	if f.get(p.Slug).Hits != 1 {
		t.Fatal("lost data after restart")
	}
	f.now = func() time.Time { return time.Unix(p.Expires, 0) }
	f.call("GET", "/s/"+p.Slug, nil, 410)
}

func TestTeamDomainsAndLandingPool(t *testing.T) {
	f := setup(t)
	s := Settings{Domains: []string{"https://a.example", "https://b.example", "https://private.example"}}
	f.call("POST", "/api/manage/settings", object{"Settings": s}, 200)
	team := Team{ID: 1, Name: "团队", Modules: "short", Domains: s.Domains[:2]}
	f.call("POST", "/api/manage/team", object{"Team": team}, 200)
	m := f.member("creator")
	if strings.Contains(m.call("GET", "/api/state", nil, 200).Body.String(), s.Domains[2]) {
		t.Fatal("unauthorized domain shown")
	}
	p := sample("short")
	p.Pool = s.Domains
	m.call("POST", "/api/projects", p, 400)
	p.Pool = team.Domains
	p = m.create(p)
	for i := range 4 {
		loc := m.call("GET", "/s/"+p.Slug, nil, 302).Header().Get("Location")
		prefix := s.Domains[i%2]
		if !strings.HasPrefix(loc, prefix) {
			t.Fatal(loc)
		}
		m.call("GET", strings.TrimPrefix(loc, prefix), nil, 302)
	}
	f.call("POST", "/api/manage/settings", object{"Settings": Settings{}}, 400)
	team.Domains = []string{}
	f.call("POST", "/api/manage/team", object{"Team": team}, 200)
	m.call("GET", "/s/"+p.Slug, nil, 410)
}
func TestRoutingGuardAndProxy(t *testing.T) {
	f := setup(t)
	p := sample("short")
	p.Mode = "random"
	p.Limit = 1
	p.Sticky = true
	p.Fallback = "https://example.org/wait"
	p.Targets[0].Disabled = true
	p = f.create(p)
	path := "/s/" + p.Slug
	if f.call("GET", path, nil, 302).Header().Get("Location") != p.Targets[1].URL {
		t.Fatal("random disabled target")
	}
	b := *f
	b.auth = nil
	w := b.call("GET", path, nil, 302)
	b.auth = w.Result().Cookies()[0]
	for range 2 {
		if b.call("GET", path, nil, 302).Header().Get("Location") != p.Fallback {
			t.Fatal("fallback cached as success")
		}
	}
	r := httptest.NewRequest("POST", testBase+"/api/manage/invite", nil)
	r.RemoteAddr = "127.0.0.1:8000"
	r.Header.Set("X-Real-IP", "192.0.2.50")
	r.AddCookie(f.auth)
	if ipOf(r) != "127.0.0.1" {
		t.Fatal("unexpected trusted address")
	}
	t.Setenv("TRUSTED_PROXY", "127.0.0.1")
	if ipOf(r) != "192.0.2.50" {
		t.Fatal("proxy IP")
	}
	rr := httptest.NewRecorder()
	f.handler.ServeHTTP(rr, r)
	if rr.Code != 403 {
		t.Fatal("missing origin marker should fail")
	}
	img := f.call("GET", "/qr/"+p.Slug, nil, 200)
	if !bytes.HasPrefix(img.Body.Bytes(), []byte("\x89PNG")) {
		t.Fatal("not a PNG")
	}
}
func TestStockIntervalBanAndEditing(t *testing.T) {
	f := setup(t)
	p := f.create(Project{Kind: "codes", Title: "兑换", Repeat: true, Interval: 120})
	path := "/api/projects/" + p.Slug + "/"
	f.call("POST", path+"import", object{"CSV": "item-1\nitem-2\nitem-3"}, 200)
	f.call("POST", path+"edit-code", object{"ID": 1, "Value": "updated"}, 200)
	f.call("POST", path+"discard", object{"ID": 3}, 200)
	now := time.Now()
	f.now = func() time.Time { return now }
	for range 2 {
		if !strings.Contains(f.call("POST", "/claim/"+p.Slug, nil, 200).Body.String(), "updated") {
			t.Fatal("interval failed")
		}
	}
	p.Blocked = []string{"admin"}
	p = f.edit(p)
	f.call("POST", "/claim/"+p.Slug, nil, 403)
	p.Blocked = nil
	f.edit(p)
	now = now.Add(2 * time.Minute)
	if !strings.Contains(f.call("POST", "/claim/"+p.Slug, nil, 200).Body.String(), "item-2") {
		t.Fatal("interval did not expire")
	}
}

func TestNotificationAdapters(t *testing.T) {
	old := client
	t.Cleanup(func() { client = old })
	t.Setenv("NOTIFY_EMAIL", "")
	t.Setenv("NOTIFY_WEBHOOK", "https://notify.example")
	for _, format := range []string{"json", "wecom", "bark", "serverchan"} {
		t.Setenv("NOTIFY_FORMAT", format)
		sent := false
		client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
			b, err := io.ReadAll(r.Body)
			if err != nil {
				t.Fatal(err)
			}
			if r.Method == "POST" && strings.Contains(string(b), "threshold-test") {
				sent = true
			}
			return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader("{}")), Header: http.Header{}}, nil
		})}
		notify("threshold-test")
		if !sent {
			t.Fatalf("missing %s notification", format)
		}
	}
}

func TestSiteIconWithoutDatabase(t *testing.T) {
	w := httptest.NewRecorder()
	(&app{}).routes().ServeHTTP(w, httptest.NewRequest("GET", testBase+"/favicon.ico", nil))
	if w.Code != 200 || !strings.Contains(w.Header().Get("Content-Type"), "image/svg+xml") {
		t.Fatal("favicon should use the embedded asset")
	}
}

func TestRequiresPostgreSQL(t *testing.T) {
	for _, address := range []string{"", "local.db", "http://example.invalid", "postgres://secret-value@%zz"} {
		a, err := openApp(address, testBase)
		if err == nil || a != nil || strings.Contains(err.Error(), "secret-value") {
			t.Fatal("invalid connection URL accepted or echoed")
		}
	}
}

func TestMultiInstanceSetupAndQuotas(t *testing.T) {
	t.Setenv("SETUP_TOKEN", "")
	t.Setenv("TRUSTED_PROXY", "")
	dsn := testDatabase(t)
	type initResult struct {
		a   *app
		err error
	}
	started := make(chan initResult, 2)
	for range 2 {
		go func() { a, err := openApp(dsn, testBase); started <- initResult{a, err} }()
	}
	servers := make([]*fixture, 2)
	for i := range servers {
		got := <-started
		if got.err != nil {
			t.Fatal(got.err)
		}
		t.Cleanup(func() { got.a.db.Close() })
		servers[i] = &fixture{app: got.a, handler: got.a.routes(), t: t, databaseURL: dsn}
	}
	// Submit the same command from two independent connection pools.
	race := func(path string, data any, want int) *httptest.ResponseRecorder {
		t.Helper()
		out := make(chan *httptest.ResponseRecorder, 2)
		for _, s := range servers {
			go func() { out <- s.raw("POST", path, strings.NewReader(encode(data)), "application/json") }()
		}
		a, b := <-out, <-out
		if b.Code == 200 {
			a, b = b, a
		}
		if a.Code != 200 || b.Code != want {
			t.Fatalf("%s: got %d and %d", path, a.Code, b.Code)
		}
		return a
	}
	res := race("/api/auth/setup", object{"Name": "Owner", "Email": "Owner@example.org", "Password": pass}, 400)
	f := servers[0]
	f.auth = res.Result().Cookies()[0]
	login := f.call("POST", "/api/auth/login", object{"Name": "oWnEr", "Password": pass}, 200)
	f.call("GET", "/api/projects", nil, 401)
	f.auth = login.Result().Cookies()[0]
	f.call("POST", "/api/manage/user", object{"User": User{Name: "owner2", Team: 1, Email: "OWNER@EXAMPLE.ORG"}, "Password": pass}, 400)
	f.call("POST", "/api/manage/team", object{"Team": Team{ID: 1, Name: "成员", Quota: 1, Modules: "group,api,short"}}, 200)
	m := f.member("teamuser")
	servers[0], servers[1] = m, m.peer()
	race("/api/projects", sample("group"), 400)
	key := parsed[map[string]string](t, m.call("POST", "/api/keys", Key{Name: "single", Quota: 1}, 200))["Token"]
	for _, s := range servers {
		s.key = key
		s.auth = nil
	}
	race("/api/projects", sample("short"), 429)
}

func TestBuiltinModules(t *testing.T) {
	f := setup(t)
	m := f.member("editor")
	p := sample("frame")
	p.FrameMode = "guide"
	p = m.create(p)
	guide := m.call("GET", "/s/"+p.Slug, nil, 200).Body.String()
	if strings.Contains(guide, "<iframe") || !strings.Contains(guide, "复制链接") || !strings.Contains(guide, p.Targets[0].URL) {
		t.Fatal("invalid guide page")
	}
	p.FrameMode = "other"
	m.call("PUT", "/api/projects/"+p.Slug, p, 400)
	c := m.create(Project{Kind: "collection", Title: "图文", Mode: "list", Targets: []Target{{Body: "<script>demo</script>"}, {Label: "second", Copy: "copy"}}})
	c.Targets[0], c.Targets[1] = c.Targets[1], c.Targets[0]
	c = m.edit(c)
	page := f.call("GET", "/s/"+c.Slug, nil, 200).Body.String()
	if !strings.Contains(page, "&lt;script&gt;demo") || !strings.Contains(page, "second") || strings.Index(page, "second") > strings.Index(page, "&lt;script&gt;demo") {
		t.Fatal("body escaping or ordering")
	}
	x := m.create(Project{Kind: "external", Title: "外链", Targets: []Target{{URL: "weixin://dl/business/?t=abc"}}})
	external := f.call("GET", "/s/"+x.Slug, nil, 200).Body.String()
	if !strings.Contains(external, "weixin://dl/business/") || !strings.Contains(external, "<small>微信</small>") {
		t.Fatal("missing external link")
	}
	f.call("POST", "/api/manage/team", object{"Team": Team{ID: 1, Name: "成员", Modules: "short"}}, 200)
	for _, p := range []Project{p, c, x} {
		m.call("GET", "/api/projects/"+p.Slug, nil, 403)
		f.call("GET", "/s/"+p.Slug, nil, 410)
	}
}

func TestBuiltinScheme(t *testing.T) {
	f := setup(t)
	input := object{"Path": "pages/home/index", "Query": "from=card&n=2"}
	const endpoint = "/api/external/scheme"
	f.member("reader").call("POST", endpoint, input, 403)
	f.call("POST", endpoint, input, 503)
	f.call("POST", endpoint, object{"Path": "https://example.org"}, 400)
	t.Setenv("MINI_APP_ID", "mini")
	t.Setenv("MINI_SECRET", "test-only")
	old := client
	t.Cleanup(func() { client = old })
	tokens := 0
	link := "weixin://dl/business/?t=demo"
	client = &http.Client{Transport: transport(func(r *http.Request) (*http.Response, error) {
		var data string
		switch r.URL.Path {
		case "/cgi-bin/token":
			tokens++
			if r.URL.Query().Get("appid") != "mini" {
				t.Fatal("wrong credentials")
			}
			data = encode(object{"access_token": "mock", "expires_in": 7200})
		case "/wxa/generatescheme":
			var v struct {
				Jump map[string]string `json:"jump_wxa"`
			}
			if r.URL.Query().Get("access_token") != "mock" || r.Method != "POST" || json.NewDecoder(r.Body).Decode(&v) != nil || v.Jump["path"] != input["Path"] || v.Jump["query"] != input["Query"] || v.Jump["env_version"] != "release" {
				t.Fatal("unexpected request")
			}
			data = encode(object{"openlink": link})
		default:
			t.Fatal("unexpected endpoint")
		}
		return &http.Response{StatusCode: 200, Body: io.NopCloser(strings.NewReader(data))}, nil
	})}
	for range 2 {
		if got := parsed[map[string]string](t, f.call("POST", endpoint, input, 200))["URL"]; got != link {
			t.Fatal("scheme response")
		}
	}
	if tokens != 1 {
		t.Fatal("mini token not cached")
	}
	link = "https://example.org"
	f.call("POST", endpoint, input, 502)
}

func TestActionInputAndStockConflicts(t *testing.T) {
	f := setup(t)
	p := f.create(sample("short"))
	path := "/api/projects/" + p.Slug + "/"
	f.call("GET", "/s/"+p.Slug, nil, 302)
	for _, body := range []any{nil, object{"Target": nil}, object{"Target": "missing"}, object{"ID": 1}} {
		f.call("POST", path+"reset", body, 400)
	}
	if f.get(p.Slug).Hits != 1 {
		t.Fatal("invalid reset changed statistics")
	}
	f.call("POST", path+"status", object{}, 400)
	f.call("POST", path+"status", object{"Disabled": false}, 200)
	c := f.create(Project{Kind: "codes", Title: "库存"})
	path = "/api/projects/" + c.Slug + "/"
	f.call("POST", path+"import", object{"CSV": "one\ntwo"}, 200)
	f.call("POST", path+"edit-code", object{"ID": 2, "Value": "  "}, 400)
	f.call("POST", "/claim/"+c.Slug, nil, 200)
	f.call("POST", path+"discard", object{"ID": 1}, 409)
	f.call("POST", path+"discard", object{"ID": 2}, 200)
	f.call("POST", path+"discard", object{"ID": 2}, 409)
}
func TestAccountDefaultsAndQuota(t *testing.T) {
	f := setup(t)
	f.call("POST", "/api/manage/user", object{"User": User{Name: "paused", Email: "paused@example.org", Team: 1, Disabled: true}, "Password": pass}, 200)
	f.call("POST", "/api/auth/login", object{"Name": "paused", "Password": pass}, 401)
	api := *f
	api.key = parsed[map[string]string](t, f.call("POST", "/api/keys", Key{Name: "single", Quota: 1, IP: "::ffff:127.0.0.1"}, 200))["Token"]
	api.call("GET", "/api/state", nil, 200)
	api.call("GET", "/api/projects", nil, 200)
	api.call("GET", "/api/projects", nil, 429)
}
func TestCanonicalBlockedIP(t *testing.T) {
	f := setup(t)
	p := sample("short")
	p.Blocked = []string{"::ffff:127.0.0.1"}
	p = f.create(p)
	f.call("GET", "/s/"+p.Slug, nil, 403)
}

func TestInvalidAdminChanges(t *testing.T) {
	f := setup(t)
	f.call("POST", "/api/manage/settings", object{"Settings": Settings{BuyURL: "https://example.org/buy"}}, 200)
	for _, in := range []object{{}, {"Settings": nil}} {
		f.call("POST", "/api/manage/settings", in, 400)
	}
	f.call("POST", "/api/manage/team", object{"Team": Team{ID: 99, Name: "missing", Domains: []string{}}}, 404)
	f.call("POST", "/api/manage/user", object{"User": User{ID: 99, Team: 1, Email: "missing@example.org"}}, 404)
	state := parsed[struct{ Settings Settings }](t, f.call("GET", "/api/state", nil, 200))
	if state.Settings.BuyURL != "https://example.org/buy" || len(state.Settings.TeamDomains) > 0 {
		t.Fatal("invalid change altered settings")
	}
}

func TestStockViews(t *testing.T) {
	f := setup(t)
	p := f.create(Project{Kind: "codes", Title: "翻页"})
	path := "/api/projects/" + p.Slug
	var csv strings.Builder
	for i := 1; i <= 101; i++ {
		fmt.Fprintf(&csv, "code-%d\n", i)
	}
	f.call("POST", path+"/import", object{"CSV": csv.String()}, 200)
	f.call("GET", "/s/"+p.Slug, nil, 200)
	if strings.Contains(f.call("GET", path+"?view=visits", nil, 200).Body.String(), "Stock") {
		t.Fatal("visit view included inventory")
	}
	type page struct {
		Stock           []Code
		Next, Remaining int
		Visits          []object
	}
	a := parsed[page](t, f.call("GET", path+"?view=stock", nil, 200))
	if len(a.Stock) != 100 || a.Next != a.Stock[99].ID || a.Remaining != 101 || a.Visits != nil {
		t.Fatal("incorrect first page")
	}
	f.call("POST", path+"/discard", object{"ID": a.Stock[0].ID}, 200)
	b := parsed[page](t, f.call("GET", path+fmt.Sprint("?view=stock&after=", a.Next), nil, 200))
	if len(b.Stock) != 1 || b.Stock[0].Value != "code-101" || b.Next != 0 || b.Remaining != 100 {
		t.Fatal("unstable cursor")
	}
	legacy := parsed[page](t, f.call("GET", path, nil, 200))
	if len(legacy.Stock) != 100 || len(legacy.Visits) != 1 {
		t.Fatal("legacy response changed")
	}
	f.call("GET", path+"?view=stock&after=-1", nil, 400)
	f.call("GET", path+"?view=other", nil, 400)
	m := f.member("another")
	m.call("GET", path+"?view=stock", nil, 404)
}

func TestMergedStickyLimit(t *testing.T) {
	f := setup(t)
	p := sample("group")
	p.Sticky = true
	dst := f.create(p)
	src := f.create(Project{Kind: "group", Title: "入口", Merge: dst.Slug, Limit: 1, Fallback: "https://example.org/full"})
	v := *f
	path := "/s/" + src.Slug
	v.auth = v.call("GET", path, nil, 200).Result().Cookies()[0]
	v.call("GET", path, nil, 200)
	fresh := *f
	fresh.auth = fresh.call("GET", path, nil, 302).Result().Cookies()[0]
	fresh.call("GET", path, nil, 302)
	other := f.create(p)
	res := v.call("GET", "/s/"+other.Slug, nil, 200)
	cookies := res.Result().Cookies()
	if len(cookies) != 1 || cookies[0].MaxAge != 604800 || cookies[0].Value != v.auth.Value {
		t.Fatal("second allocation did not renew browser lifetime")
	}
	if f.get(src.Slug).Hits != 1 || f.get(dst.Slug).Hits != 1 {
		t.Fatal("repeat or fallback counted")
	}
}

func TestStaleConsoleActions(t *testing.T) {
	f := setup(t)
	p := f.create(sample("short"))
	path := "/api/projects/" + p.Slug
	f.call("GET", "/s/"+p.Slug, nil, 302)
	p.Title = "新版"
	updated := f.edit(p)
	stale := fmt.Sprint("?version=", p.Version)
	f.call("POST", path+"/status"+stale, object{"Disabled": true}, 409)
	f.call("POST", path+"/reset"+stale, object{}, 409)
	f.call("DELETE", path+stale, nil, 409)
	if x := f.get(p.Slug); x.Disabled || x.Hits != 1 {
		t.Fatal("stale changes applied")
	}
	f.call("DELETE", path+fmt.Sprint("?version=", updated.Version), nil, 200)
	replacement := sample("short")
	replacement.Slug = p.Slug
	next := f.create(replacement)
	if next.ProjectID == p.ProjectID || next.Version != p.Version {
		t.Fatal("unexpected project generation")
	}
	f.call("DELETE", path+fmt.Sprintf("?version=%d&project=%d", p.Version, p.ProjectID), nil, 409)
	p.Targets = nil
	f.call("PUT", path, p, 409)
	f.call("GET", "/s/"+next.Slug+"?utm_source=%00", nil, 302)
	f.call("GET", "/s/"+next.Slug+"?utm_source=%ff", nil, 302)
	if f.get(next.Slug).Hits != 2 {
		t.Fatal("malformed tracking disrupted visit")
	}
}
