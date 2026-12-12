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

func source(ua string) (string, string) {
	ua = strings.ToLower(ua)
	os, client := "Other", "Browser"
	for _, pair := range [][2]string{{"android", "Android"}, {"iphone", "iOS"}, {"ipad", "iOS"}, {"ipod", "iOS"}, {"windows", "Windows"}, {"macintosh", "Mac"}, {"linux", "Linux"}} {
		if strings.Contains(ua, pair[0]) {
			os = pair[1]
			break
		}
	}
	for _, pair := range [][2]string{{"micromessenger", "wechat"}, {"aweme", "douyin"}, {"douyin", "douyin"}, {"qq/", "qq"}, {"weibo", "weibo"}, {"alipay", "alipay"}, {"dingtalk", "dingtalk"}, {"edg/", "Edge"}, {"chrome/", "Chrome"}, {"safari/", "Safari"}, {"firefox/", "Firefox"}} {
		if strings.Contains(ua, pair[0]) {
			client = pair[1]
			break
		}
	}
	return os, client
}
func (q *request) restriction(p Project, os, client string) bool {
	var active bool
	check(q.row(`SELECT EXISTS(SELECT 1 FROM users u JOIN teams t ON t.id=u.team WHERE u.id=$1 AND NOT u.disabled AND (expires=0 OR expires>$2) AND (u.admin OR $3::text=ANY(string_to_array(t.modules,','))))`, p.Owner, q.unix(), p.Kind).Scan(&active))
	if len(q.settings.TeamDomains) > 0 {
		var owner User
		if !owner.read(q.row(selectUsers+"WHERE u.id=$1", p.Owner)) {
			fail(410, "项目已失效")
		}
		for _, d := range p.domains() {
			if !q.domainAllowed(d, owner) {
				fail(410, "项目使用的域名已停止授权")
			}
		}
	}
	if !active || p.Disabled || p.Expires != 0 && p.Expires <= q.unix() {
		fail(410, "此项目已暂停或过期")
	}
	ip := net.ParseIP(ipOf(q.r))
	if ip != nil && slices.ContainsFunc(p.Blocked, func(entry string) bool { return ip.Equal(net.ParseIP(entry)) }) {
		fail(403, "此来源不可访问")
	}
	mobile := os == "iOS" || os == "Android"
	return p.Audience == "" || p.Audience == client || p.Audience == "mobile" && mobile || p.Audience == "desktop" && !mobile || p.Audience == strings.ToLower(os)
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
func (q *request) choose(p Project, device, visitor string) ([]Target, bool) {
	if p.Kind == "codes" {
		return nil, false
	}
	options := []Target{}
	specific := []Target{}
	var previous string
	if p.Sticky {
		found(q.row("SELECT target FROM sticky WHERE slug=$1 AND visitor=$2 AND expires>$3", p.Slug, visitor, q.unix()).Scan(&previous))
	}
	for _, t := range p.Targets {
		if t.Disabled {
			continue
		}
		if p.Mode == "device" && t.Device != "" && t.Device != device {
			continue
		}
		if previous == t.ID {
			return []Target{t}, true
		}
		if t.Limit > 0 && t.Hits >= t.Limit {
			continue
		}
		if p.Mode == "device" && t.Device == device {
			specific = append(specific, t)
		} else {
			options = append(options, t)
		}
	}
	if len(specific) > 0 {
		options = specific
	}
	if len(options) == 0 {
		return nil, false
	}
	i := 0
	switch p.Mode {
	case "round":
		i = p.cursor % len(options)
	case "random":
		n, e := rand.Int(rand.Reader, big.NewInt(int64(len(options))))
		check(e)
		i = int(n.Int64())
	case "list", "carousel":
		if p.Kind == "shop" || p.Kind == "collection" {
			return options, false
		}
	}
	return []Target{options[i]}, false
}
func (q *request) record(p Project, target, device, client, campaign string) string {
	receipt := token(20)
	q.exec(`INSERT INTO hits(slug,target,day,hour,at,ip,device,app,campaign,receipt) VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9,$10)`, p.Slug, target, q.nowTime.Format(time.DateOnly), q.nowTime.Hour(), q.unix(), ipOf(q.r), device, client, campaign, receipt)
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
	if !q.restriction(p, device, client) {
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
	if p.Merge != "" {
		dst := q.lockProject(p.Merge)
		if dst.Owner != p.Owner || dst.Kind != "group" || !q.restriction(dst, device, client) {
			fail(403, "并流目标不可用")
		}
		entry := p
		merged = &entry
		p = dst
	}
	// The cursor records all successful allocations since the last reset.
	p.Hits = p.cursor
	if slices.ContainsFunc(p.Targets, func(t Target) bool { return t.Limit > 0 }) {
		rows := q.rows("SELECT target,count(*) FROM exposures WHERE slug=$1 GROUP BY target", p.Slug)
		counts := make(map[string]int)
		for rows.Next() {
			var target string
			var count int
			check(rows.Scan(&target, &count))
			counts[target] = count
		}
		check(rows.Err())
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
	options, repeat := q.choose(p, device, visitorHash)
	if !repeat && merged != nil && merged.Limit > 0 && merged.cursor >= merged.Limit {
		q.unavailable(*merged, "并流入口已达到上限")
		return
	}
	if !repeat && p.Limit > 0 && p.Hits >= p.Limit {
		q.unavailable(p, "此项目已达到访问上限")
		return
	}
	if len(options) == 0 && p.Kind != "codes" {
		q.unavailable(p, "暂无可用目标，请联系发布者")
		return
	}
	var t Target
	if len(options) > 0 {
		t = options[0]
	}
	receipt := ""
	if !repeat {
		if p.Sticky && len(options) > 0 {
			q.exec("DELETE FROM sticky WHERE expires<=$1", q.unix())
			q.exec(`INSERT INTO sticky VALUES($1,$2,$3,$4) ON CONFLICT(slug,visitor) DO UPDATE SET target=excluded.target,expires=excluded.expires`, p.Slug, visitorHash, t.ID, q.unix()+604800)
		}
		if merged != nil {
			q.record(*merged, "merge", device, client, campaign)
		}
		receipt = q.record(p, t.ID, device, client, campaign)
		if len(options) > 0 {
			targets := make([]string, len(options))
			for i, extra := range options {
				targets[i] = extra.ID
			}
			q.exec("INSERT INTO exposures(slug,target,receipt) SELECT $1,unnest($2::text[]),$3", p.Slug, targets, receipt)
		}
	}
	q.commit()
	// An existing browser can start a new seven-day assignment on another project.
	if !newVisitor && p.Sticky && !repeat && len(options) > 0 {
		q.setCookie("visitor", visitor, 604800)
	}
	if merged != nil && merged.Notify && !repeat && merged.Limit > 0 && merged.cursor+1 == merged.Limit {
		go notify(merged.Title)
	}
	if p.Notify && !repeat && (p.Limit > 0 && p.Hits+1 == p.Limit || slices.ContainsFunc(options, func(t Target) bool { return t.Limit > 0 && t.Hits+1 == t.Limit })) {
		go notify(p.Title)
	}
	if p.Kind == "channel" || p.Kind == "short" {
		http.Redirect(q.w, q.r, t.URL, http.StatusFound)
		return
	}
	for i := range options {
		if options[i].Image != "" {
			options[i].Image = q.imageURL(options[i].Image)
		} else if p.Kind == "group" || p.Kind == "service" {
			png, e := qrcode.Encode(options[i].URL, qrcode.Medium, 480)
			if e != nil {
				fail(422, "链接过长，无法生成二维码")
			}
			options[i].Image = "data:image/png;base64," + base64.StdEncoding.EncodeToString(png)
		}
	}
	h := q.nowTime.Format("15:04")
	online := false
	if p.Hours != "" {
		start, end := p.Hours[:5], p.Hours[6:]
		online = start <= end && h >= start && h < end || start > end && (h >= start || h < end)
	}
	cover := q.imageURL(p.Cover)
	if cover == "" && len(options) > 0 {
		cover = options[0].Image
	}
	render(q.w, 200, object{"P": p, "Items": options, "Cover": cover, "Receipt": receipt, "Online": online, "WX": wxEnabled() && (p.Kind == "share" || p.Kind == "external"), "Year": q.nowTime.Year()})
}
func (q *request) event() {
	var in struct{ Action, Target string }
	decode(q.r, &in)
	require(slices.Contains([]string{"press", "copy", "click"}, in.Action), "事件无效")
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
		if externalURL(s) || strings.HasPrefix(s, "data:image/png;base64,") {
			return template.URL(s)
		}
		return ""
	},
	"isApp": func(s string) bool { return externalURL(s) && !httpURL(s) },
	"host": func(s string) string {
		u, e := url.Parse(s)
		if e == nil {
			switch u.Scheme {
			case "weixin":
				return "微信"
			case "snssdk1128", "aweme":
				return "抖音"
			}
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
