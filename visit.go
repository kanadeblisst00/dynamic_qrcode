package main

import (
	"bytes"
	"crypto/rand"
	"encoding/base64"
	"html/template"
	"math/big"
	"net"
	"net/http"
	"net/url"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/skip2/go-qrcode"
)

var (
	osPatterns = [][2]string{
		{"android", "Android"}, {"iphone", "iOS"}, {"ipad", "iOS"}, {"ipod", "iOS"},
		{"windows", "Windows"}, {"macintosh", "Mac"}, {"linux", "Linux"},
	}
	clientPatterns = [][2]string{
		{"micromessenger", "wechat"}, {"aweme", "douyin"}, {"douyin", "douyin"},
		{"qq/", "qq"}, {"weibo", "weibo"}, {"alipay", "alipay"}, {"dingtalk", "dingtalk"},
		{"kuaishou", "kuaishou"}, {"ksnebula", "kuaishou"}, {"xhs", "xiaohongshu"},
		{"zhihu", "zhihu"}, {"baiduboxapp", "baidu"}, {"ucbrowser", "UC"}, {"mqqbrowser", "QQBrowser"},
		{"edg/", "Edge"}, {"edgios/", "Edge"}, {"edga/", "Edge"},
		{"crios/", "Chrome"}, {"fxios/", "Firefox"},
		{"chrome/", "Chrome"}, {"safari/", "Safari"}, {"firefox/", "Firefox"},
	}
	validEventActions = []string{"press", "copy", "click"}
)

func source(ua string) (string, string) {
	ua = strings.ToLower(ua)
	os, client := "Other", "Browser"
	for _, pair := range osPatterns {
		if strings.Contains(ua, pair[0]) {
			os = pair[1]
			break
		}
	}
	for _, pair := range clientPatterns {
		if strings.Contains(ua, pair[0]) {
			client = pair[1]
			break
		}
	}
	return os, client
}
func (q *request) restriction(p Project, os, client string) (bool, int) {
	var owner User
	if !owner.read(q.row(selectUsers+`WHERE u.id=$1 AND NOT u.disabled AND (u.expires=0 OR u.expires>$2) AND (u.admin OR $3::text=ANY(string_to_array(g.modules,',')))`, p.Owner, q.unix(), p.Kind)) {
		fail(410, "此项目已暂停或过期")
	}
	maxVisits := owner.MaxVisits
	if owner.Admin {
		maxVisits = 0
	}
	if len(q.settings.TeamDomains) > 0 {
		for _, d := range p.domains() {
			if !q.domainAllowed(d, owner) {
				fail(410, "项目使用的域名已停止授权")
			}
		}
	}
	if p.Disabled || p.Expires != 0 && p.Expires <= q.unix() {
		fail(410, "此项目已暂停或过期")
	}
	ip := net.ParseIP(ipOf(q.r))
	if ip != nil && slices.ContainsFunc(p.Blocked, func(entry string) bool { return ip.Equal(net.ParseIP(entry)) }) {
		fail(403, "此来源不可访问")
	}
	mobile := os == "iOS" || os == "Android"
	return p.Audience == "" || p.Audience == client || p.Audience == "mobile" && mobile || p.Audience == "desktop" && !mobile || p.Audience == strings.ToLower(os), maxVisits
}
func (q *request) unavailable(p Project, msg string) {
	if p.Fallback != "" {
		q.commit()
		http.Redirect(q.w, q.r, p.Fallback, http.StatusFound)
		return
	}
	fail(410, msg)
}
func (q *request) chain(p Project) bool {
	// Only the final hop allocates a target or records a visit.
	stage := q.r.URL.Query().Get("_step")
	base, next := p.Entry, "entry"
	if stage == "landing" {
		return false
	}
	if stage == "entry" || base == "" {
		base, next = p.Landing, "landing"
		if len(p.Pool) > 0 {
			base = p.Pool[p.cursor%len(p.Pool)]
		}
	}
	if base == "" {
		return false
	}
	values := q.r.URL.Query()
	values.Set("_step", next)
	q.commit()
	http.Redirect(q.w, q.r, base+"/s/"+p.Slug+"?"+values.Encode(), 302)
	return true
}
func chooseFrom(targets []Target, mode, device string, cursor int, previous string) (Target, bool, bool) {
	options := []Target{}
	specific := []Target{}
	for _, t := range targets {
		if t.Disabled || t.pendingSync() {
			continue
		}
		if mode == "device" && t.Device != "" && t.Device != device {
			continue
		}
		if t.MemberLimit > 0 && t.MemberCount >= t.MemberLimit {
			continue
		}
		if previous != "" && previous == t.ID {
			return t, true, true
		}
		if t.Limit > 0 && t.Hits >= t.Limit {
			continue
		}
		if mode == "device" && t.Device == device {
			specific = append(specific, t)
		} else {
			options = append(options, t)
		}
	}
	if len(specific) > 0 {
		options = specific
	}
	if len(options) == 0 {
		return Target{}, false, false
	}
	i := 0
	switch mode {
	case "round":
		i = cursor % len(options)
	case "random":
		n, e := rand.Int(rand.Reader, big.NewInt(int64(len(options))))
		check(e)
		i = int(n.Int64())
	}
	return options[i], true, false
}
func chooseTargets(p Project, device, previous string) ([]Target, bool, bool) {
	if !p.Tabs {
		t, ok, repeat := chooseFrom(p.Targets, p.Mode, device, p.cursor, previous)
		if !ok {
			return nil, false, false
		}
		return []Target{t}, true, repeat
	}
	prevSet := make(map[string]bool)
	for _, id := range strings.Split(previous, ",") {
		if id != "" {
			prevSet[id] = true
		}
	}
	order := []string{}
	groups := make(map[string][]Target)
	for _, t := range p.Targets {
		g := t.Group
		if g == "" {
			g = "默认"
		}
		if _, exists := groups[g]; !exists {
			order = append(order, g)
		}
		groups[g] = append(groups[g], t)
	}
	items := make([]Target, 0, len(order))
	allRepeat := true
	for _, g := range order {
		groupPrev := ""
		for _, t := range groups[g] {
			if t.ID != "" && prevSet[t.ID] {
				groupPrev = t.ID
				break
			}
		}
		t, ok, rep := chooseFrom(groups[g], p.Mode, device, p.cursor, groupPrev)
		if !ok {
			continue
		}
		if t.Group == "" {
			t.Group = g
		}
		items = append(items, t)
		if !rep {
			allRepeat = false
		}
	}
	if len(items) == 0 {
		return nil, false, false
	}
	return items, true, allRepeat
}
func (q *request) choose(p Project, device, visitor string) ([]Target, bool, bool) {
	var previous string
	if p.Sticky {
		found(q.row("SELECT target FROM sticky WHERE slug=$1 AND visitor=$2 AND expires>$3", p.Slug, visitor, q.unix()).Scan(&previous))
	}
	return chooseTargets(p, device, previous)
}
func (q *request) record(p Project, target, device, client, campaign string) string {
	receipt := token(20)
	ip := ipOf(q.r)
	province, city := q.geoLookup(q.r, ip)
	q.exec(`INSERT INTO hits(slug,target,day,hour,at,ip,province,city,device,app,campaign,receipt) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12)`, p.Slug, target, q.nowTime.Format(time.DateOnly), q.nowTime.Hour(), q.unix(), ip, province, city, device, client, campaign, receipt)
	q.exec("UPDATE projects SET cursor=cursor+1 WHERE slug=$1", p.Slug)
	return receipt
}
func (q *request) visit() {
	slug := q.r.PathValue("slug")
	if slug == "" || slug == "index.php" {
		slug = q.r.URL.Query().Get("key")
	}
	p := q.lockProject(slug)
	device, client := source(q.r.UserAgent())
	ok, ownerMaxVisits := q.restriction(p, device, client)
	if !ok {
		q.unavailable(p, "请使用指定设备或应用访问")
		return
	}
	if q.chain(p) {
		return
	}
	campaign := q.r.URL.Query().Get("utm_source")
	if len(campaign) > 128 || !utf8.ValidString(campaign) || strings.ContainsRune(campaign, 0) {
		campaign = ""
	}
	var merged *Project
	mergedMaxVisits := 0
	if p.Merge != "" {
		dst := q.lockProject(p.Merge)
		dstOK, dstMaxVisits := q.restriction(dst, device, client)
		if dst.Owner != p.Owner || dst.Kind != "group" || !dstOK {
			fail(403, "并流目标不可用")
		}
		entry := p
		merged = &entry
		mergedMaxVisits = ownerMaxVisits
		p = dst
		ownerMaxVisits = dstMaxVisits
	}
	// The cursor records all successful allocations since the last reset.
	p.Hits = p.cursor
	if slices.ContainsFunc(p.Targets, func(t Target) bool { return t.Limit > 0 }) {
		counts := make(map[string]int)
		func() {
			rows := q.rows("SELECT target,count(*) FROM exposures WHERE slug=$1 GROUP BY target", p.Slug)
			defer rows.Close()
			for rows.Next() {
				var target string
				var count int
				check(rows.Scan(&target, &count))
				counts[target] = count
			}
			check(rows.Err())
		}()
		for i := range p.Targets {
			p.Targets[i].Hits = counts[p.Targets[i].ID]
		}
	}
	visitor := q.cookie("visitor")
	newVisitor := p.Sticky && visitor == ""
	if newVisitor {
		visitor = token(16)
		q.setCookie("visitor", visitor, 604800)
	}
	visitorHash := digest(visitor)
	items, okTarget, repeat := q.choose(p, device, visitorHash)
	effectiveLimit := p.Limit
	if ownerMaxVisits > 0 && (effectiveLimit == 0 || ownerMaxVisits < effectiveLimit) {
		effectiveLimit = ownerMaxVisits
	}
	mergedLimit := 0
	if merged != nil {
		mergedLimit = merged.Limit
		if mergedMaxVisits > 0 && (mergedLimit == 0 || mergedMaxVisits < mergedLimit) {
			mergedLimit = mergedMaxVisits
		}
	}
	if !repeat && merged != nil && mergedLimit > 0 && merged.cursor >= mergedLimit {
		q.unavailable(*merged, "并流入口已达到上限")
		return
	}
	if !repeat && effectiveLimit > 0 && p.Hits >= effectiveLimit {
		q.unavailable(p, "此项目已达到访问上限")
		return
	}
	if !okTarget {
		q.unavailable(p, "暂无可用目标，请联系发布者")
		return
	}
	receipt := ""
	if !repeat {
		if p.Sticky {
			ids := make([]string, len(items))
			for i, item := range items {
				ids[i] = item.ID
			}
			q.exec("DELETE FROM sticky WHERE slug=$1 AND expires<=$2", p.Slug, q.unix())
			q.exec(`INSERT INTO sticky VALUES($1,$2,$3,$4) ON CONFLICT(slug,visitor) DO UPDATE SET target=excluded.target,expires=excluded.expires`, p.Slug, visitorHash, strings.Join(ids, ","), q.unix()+604800)
		}
		if merged != nil {
			q.record(*merged, "merge", device, client, campaign)
		}
		receipt = q.record(p, items[0].ID, device, client, campaign)
		for _, item := range items {
			q.exec("INSERT INTO exposures(slug,target,receipt) VALUES($1,$2,$3)", p.Slug, item.ID, receipt)
		}
	}
	q.commit()
	// An existing browser can start a new seven-day assignment on another project.
	if !newVisitor && p.Sticky && !repeat {
		q.setCookie("visitor", visitor, 604800)
	}
	if merged != nil && merged.Notify && !repeat && mergedLimit > 0 && merged.cursor+1 == mergedLimit {
		notifyAsync(merged.Title)
	}
	if p.Notify && !repeat {
		hitLimit := effectiveLimit > 0 && p.Hits+1 == effectiveLimit
		if !hitLimit {
			for _, item := range items {
				if item.Limit > 0 && item.Hits+1 == item.Limit {
					hitLimit = true
					break
				}
			}
		}
		if hitLimit {
			notifyAsync(p.Title)
		}
	}
	if p.Kind == "channel" || p.Kind == "short" {
		http.Redirect(q.w, q.r, items[0].URL, http.StatusFound)
		return
	}
	for i := range items {
		if items[i].Image != "" {
			items[i].Image = q.imageURL(items[i].Image)
		} else if p.Kind == "group" {
			png, e := encodeStyledGroupQR(items[i].URL, p.QRStyle, defaultGroupQRSize)
			if e != nil {
				png, e = qrcode.Encode(items[i].URL, qrcode.Medium, 480)
			}
			if e != nil {
				fail(422, "链接过长，无法生成二维码")
			}
			items[i].Image = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
		} else if p.Kind == "service" {
			png, e := qrcode.Encode(items[i].URL, qrcode.Medium, 480)
			if e != nil {
				fail(422, "链接过长，无法生成二维码")
			}
			items[i].Image = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
		}
	}
	h := q.nowTime.Format("15:04")
	online := false
	if p.Hours != "" {
		start, end := p.Hours[:5], p.Hours[6:]
		online = start <= end && h >= start && h < end || start > end && (h >= start || h < end)
	}
	cover := q.imageURL(p.Cover)
	if cover == "" {
		cover = items[0].Image
	}
	qrStyle := ""
	if p.Kind == "group" {
		qrStyle = normalizeQRStyle(p.QRStyle)
	}
	render(q.w, 200, object{"P": p, "Items": items, "Cover": cover, "Receipt": receipt, "Online": online, "QRStyle": qrStyle})
}
func (q *request) event() {
	var in struct{ Action, Target string }
	decode(q.r, &in)
	require(slices.Contains(validEventActions, in.Action), "事件无效")
	receipt := q.r.PathValue("receipt")
	if in.Target != "" {
		var valid bool
		check(q.row("SELECT EXISTS(SELECT 1 FROM exposures WHERE receipt=$1 AND target=$2)", receipt, in.Target).Scan(&valid))
		require(valid, "目标不匹配")
	}
	q.exec("UPDATE hits SET action=$1,target=coalesce(nullif($2,''),target) WHERE receipt=$3 AND at>=$4 AND action=''", in.Action, in.Target, receipt, q.unix()-3600)
	q.send(object{})
}

var landing = template.Must(template.New("landing.html").Funcs(template.FuncMap{
	"safe": func(s string) template.URL {
		if httpURL(s) || strings.HasPrefix(s, "data:image/png;base64,") {
			return template.URL(s)
		}
		return ""
	},
	"host": func(s string) string {
		u, e := url.Parse(s)
		if e == nil {
			return u.Hostname()
		}
		return ""
	},
}).ParseFS(files, "web/landing.html"))

func render(w http.ResponseWriter, status int, v object) {
	var b bytes.Buffer
	check(landing.Execute(&b, v))
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.WriteHeader(status)
	_, _ = w.Write(b.Bytes())
}
func renderError(w http.ResponseWriter, p problem) { render(w, p.status, object{"Error": p.message}) }
