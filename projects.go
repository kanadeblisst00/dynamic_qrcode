package main

import (
	"encoding/json"
	"net"
	"net/url"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/skip2/go-qrcode"
)

type Target struct {
	ID, Label, URL, Image, Copy, Body, Price, Original, Device string
	Disabled                                                   bool
	Limit, Hits, Actions                                       int
}
type Project struct {
	Pool                                                                   []string
	Slug, Kind, Title, Note, Mode, Audience, Fallback, Merge, Hours, Cover string
	Domain, Entry, Landing, FrameMode                                      string
	Disabled, Sticky, Notify, Repeat                                       bool
	Expires, Created, Updated                                              int64
	Interval, Limit, Version, Hits, Today, Actions, Remaining              int
	Targets                                                                []Target
	Blocked                                                                []string
	URL                                                                    string
	ProjectID                                                              int
	Owner                                                                  int `json:"-"`
	cursor                                                                 int
}

func httpURL(s string) bool {
	u, e := url.Parse(s)
	return e == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Hostname() != "" && u.User == nil && !strings.ContainsAny(s, "\\ \r\n\t") && len(s) <= 4096
}
func externalURL(s string) bool {
	if httpURL(s) {
		return true
	}
	u, e := url.Parse(s)
	return e == nil && (u.Scheme == "weixin" || u.Scheme == "snssdk1128" || u.Scheme == "aweme") && u.Hostname() != "" && !strings.ContainsAny(s, "\\ \r\n\t")
}

var slugRE = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,48}$`)
var mediaRE = regexp.MustCompile(`^/media/[a-f0-9]{32}$`)
var hoursRE = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d-([01]\d|2[0-3]):[0-5]\d$`)

func (q *request) picture(s string, ids map[string]bool) string {
	if s == "" {
		return ""
	}
	for _, prefix := range []string{q.base, q.settings.ImageBase} {
		if prefix != "" && strings.HasPrefix(s, prefix+"/media/") {
			s = strings.TrimPrefix(s, prefix)
			break
		}
	}
	if mediaRE.MatchString(s) {
		ids[strings.TrimPrefix(s, "/media/")] = true
	} else {
		require(httpURL(s), "请填写完整的图片地址或从素材库选择")
	}
	return s
}
func (q *request) imageURL(s string) string {
	if !mediaRE.MatchString(s) {
		return s
	}
	if q.settings.ImageBase != "" {
		return q.settings.ImageBase + s
	}
	return q.base + s
}
func (q *request) domainAllowed(d string, u User) bool {
	if d == "" {
		return true
	}
	domains, limited := q.settings.TeamDomains[u.Team]
	return slices.Contains(q.settings.Domains, d) && (u.Admin || !limited || slices.Contains(domains, d))
}
func (p Project) domains() []string { return append([]string{p.Domain, p.Entry, p.Landing}, p.Pool...) }
func (q *request) validate(p *Project, old Project) {
	q.allow(p.Kind)
	require(slices.Contains(kinds, p.Kind), "项目类型无效")
	p.Title = strings.TrimSpace(p.Title)
	require(p.Title != "" && utf8.RuneCountInString(p.Title) <= 100 && len(p.Note) <= 4096, "请填写 100 字以内的标题并检查备注")
	if p.Slug == "" {
		p.Slug = token(4)
	}
	require(slugRE.MatchString(p.Slug) && !slices.Contains([]string{"api", "web", "media", "console", "install", "event", "claim", "qr"}, p.Slug), "短码需为 3 至 48 位字母、数字、下划线或连字符，且不能是保留名称")
	if p.Kind == "frame" && p.FrameMode == "" {
		p.FrameMode = "embed"
	}
	require(p.FrameMode == "" || p.Kind == "frame" && (p.FrameMode == "embed" || p.FrameMode == "guide"), "嵌入页面的展示方式无效")
	if p.Mode == "" {
		p.Mode = "sequence"
	}
	if p.Mode == "list" || p.Mode == "carousel" {
		require((p.Kind == "shop" || p.Kind == "collection") && !p.Sticky, "此项目不支持多目标同时展示")
	}
	require(slices.Contains([]string{"sequence", "round", "random", "device", "carousel", "list"}, p.Mode), "分配模式无效")
	require(slices.Contains([]string{"", "wechat", "ios", "android", "mobile", "desktop", "qq", "douyin"}, p.Audience), "访问限制无效")
	require(p.Hours == "" || hoursRE.MatchString(p.Hours), "请使用 09:00-18:00 格式")
	require(len(p.Pool) == 0 || p.Kind == "short" && len(p.Pool) <= 50 && p.Landing == "", "轮询落地域名时请留空固定落地域名")
	for _, domain := range p.domains() {
		require(q.domainAllowed(domain, q.user), "请选择已配置的域名")
	}
	require(p.Fallback == "" || httpURL(p.Fallback), "备用链接无效")
	require(p.Limit >= 0 && p.Interval >= 0 && p.Interval <= 31536000 && p.Expires >= 0, "上限或间隔无效")
	if p.Merge != "" {
		require(p.Kind == "group" && p.Slug != p.Merge, "仅群活码支持并流到其他群")
		dst := q.owned(p.Merge)
		require(dst.Kind == "group" && dst.Merge == "", "请选择没有并流的群活码")
		var incoming int
		check(q.row("SELECT count(*) FROM projects WHERE owner=$1 AND data->>'Merge'=$2", q.user.ID, p.Slug).Scan(&incoming))
		require(incoming == 0, "被并流的项目不能再次并流")
	}
	for _, d := range p.Pool {
		require(d != "", "轮询域名不能为空")
	}
	assets := make(map[string]bool)
	p.Cover = q.picture(p.Cover, assets)
	require(len(p.Targets) <= 100 && len(p.Blocked) <= 1000, "目标或黑名单数量超出限制")
	for _, ip := range p.Blocked {
		require(net.ParseIP(ip) != nil || p.Kind == "codes" && username.MatchString(ip), "黑名单格式错误")
	}
	require(len(p.Targets) > 0 || p.Kind == "codes" || p.Merge != "", "请添加至少一个目标")
	seen := map[string]bool{}
	for i := range p.Targets {
		t := &p.Targets[i]
		t.Image = q.picture(t.Image, assets)
		if t.ID != "" {
			require(slices.ContainsFunc(old.Targets, func(v Target) bool { return v.ID == t.ID }) && !seen[t.ID], "无效的目标编号")
		} else {
			t.ID = token(8)
		}
		seen[t.ID] = true
		require(t.Body == "" || p.Kind == "collection" && len(t.Body) <= 8192, "请检查图文正文长度与项目类型")
		require(t.Limit >= 0 && len(t.Label) <= 500 && len(t.Copy) <= 8192 && len(t.Price) <= 60 && len(t.Original) <= 60, "请检查目标内容及阈值")
		require(slices.Contains([]string{"", "iOS", "Android", "Windows", "Mac", "Linux", "Other"}, t.Device), "设备类型无效")
		require(t.URL == "" || httpURL(t.URL) || p.Kind == "external" && externalURL(t.URL), "请填写有效的目标链接")
		switch p.Kind {
		case "group", "service":
			require(t.Image != "" || t.URL != "", "请提供二维码图片或链接")
			if t.Image == "" {
				_, err := qrcode.New(t.URL, qrcode.Medium)
				require(err == nil, "链接过长，无法生成二维码")
			}
		case "shop":
			require(t.Copy != "" || t.URL != "", "请填写淘口令或商品链接")
		case "collection":
			require(t.Image != "" || t.URL != "" || strings.TrimSpace(t.Body) != "" || t.Copy != "", "请填写图文内容、复制内容或链接")
		case "external":
			require(t.Image != "" || t.URL != "", "请填写图片或跳转地址")
		case "codes":
			fail(400, "请通过库存管理导入卡密")
		default:
			require(t.URL != "", "请提供目标链接")
		}
		t.Hits, t.Actions = 0, 0
	}
	if len(assets) > 0 {
		ids := make([]string, 0, len(assets))
		for id := range assets {
			ids = append(ids, id)
		}
		var owned int
		check(q.row("SELECT count(*) FROM assets WHERE owner=$1 AND id=ANY($2::text[])", q.user.ID, ids).Scan(&owned))
		require(owned == len(ids), "素材不存在或无权使用")
	}
	p.Owner = q.user.ID
	p.Hits, p.Today, p.Actions, p.Remaining = 0, 0, 0, 0
	p.URL = ""
	p.ProjectID = 0
	require(len(encode(p)) <= 256<<10, "项目内容过长，请减少目标或缩短文案")
}

const projectSelect = `SELECT slug,owner,kind,data,created,updated,version,cursor,seq FROM projects `

func (q *request) readProject(s scanner) Project {
	var raw, slug, kind string
	var owner, version, cursor, seq int
	var created, updated int64
	if !found(s.Scan(&slug, &owner, &kind, &raw, &created, &updated, &version, &cursor, &seq)) {
		fail(404, "项目不存在")
	}
	var p Project
	check(json.Unmarshal([]byte(raw), &p))
	p.Owner, p.Slug, p.Kind, p.Version, p.Created, p.Updated, p.cursor = owner, slug, kind, version, created, updated, cursor
	p.ProjectID = seq
	base := p.Domain
	if base == "" {
		base = q.base
	}
	p.URL = base + "/s/" + slug
	return p
}
func (q *request) load(slug string) Project {
	return q.readProject(q.row(projectSelect+"WHERE slug=$1", slug))
}

// Keep target selection, limits and inventory allocation atomic across instances.
func (q *request) lockProject(slug string) Project {
	return q.readProject(q.row(projectSelect+"WHERE slug=$1 FOR NO KEY UPDATE", slug))
}
func (q *request) owned(slug string) Project {
	stmt := projectSelect + "WHERE slug=$1 AND owner=$2"
	if q.r.Method != "GET" {
		stmt += " FOR NO KEY UPDATE"
	} else if q.apiKey {
		// Bearer reads update quota under READ COMMITTED. Keep the slug bound to
		// this project until all dependent queries have finished.
		stmt += " FOR KEY SHARE"
	}
	p := q.readProject(q.row(stmt, slug, q.user.ID))
	q.allow(p.Kind)
	return p
}

// One PostgreSQL snapshot for all counters, independent of the number of projects.
func (q *request) summaries(projects ...*Project) {
	if len(projects) == 0 {
		return
	}
	bySlug := make(map[string]*Project, len(projects))
	slugs := make([]string, len(projects))
	for i := range projects {
		p := projects[i]
		p.Hits, p.Today, p.Actions, p.Remaining = 0, 0, 0, 0
		bySlug[p.Slug] = p
		slugs[i] = p.Slug
	}
	rs := q.rows(`SELECT slug, '', count(*), count(*) FILTER (WHERE day=$2), count(*) FILTER (WHERE action<>''), 0
		FROM hits WHERE slug=ANY($1::text[]) GROUP BY slug
		UNION ALL
		SELECT e.slug, e.target, count(*), 0, count(*) FILTER (WHERE h.action<>'' AND h.target=e.target), 0
		FROM exposures e JOIN hits h USING(receipt) WHERE e.slug=ANY($1) GROUP BY e.slug,e.target
		UNION ALL
		SELECT slug, '', 0, 0, 0, count(*) FROM stock WHERE slug=ANY($1) AND claimant IS NULL GROUP BY slug`, slugs, q.nowTime.Format(time.DateOnly))
	defer rs.Close()
	for rs.Next() {
		var slug, target string
		var hits, today, actions, remaining int
		check(rs.Scan(&slug, &target, &hits, &today, &actions, &remaining))
		p := bySlug[slug]
		if target == "" {
			p.Hits += hits
			p.Today += today
			p.Actions += actions
			p.Remaining += remaining
			continue
		}
		for i := range p.Targets {
			if p.Targets[i].ID == target {
				p.Targets[i].Hits, p.Targets[i].Actions = hits, actions
				break
			}
		}
	}
	check(rs.Err())
}
func (q *request) list() {
	q.login()
	stmt := projectSelect + "WHERE owner=$1"
	if q.apiKey {
		stmt += " AND kind=ANY($2::text[])"
	}
	stmt += " ORDER BY updated DESC,seq DESC"
	if q.apiKey {
		stmt += " FOR KEY SHARE"
	}
	args := []any{q.user.ID}
	if q.apiKey {
		args = append(args, q.projectKinds("read"))
	}
	rows := q.rows(stmt, args...)
	projects := []*Project{}
	for rows.Next() {
		p := q.readProject(rows)
		if q.user.can(p.Kind) {
			projects = append(projects, &p)
		}
	}
	check(rows.Err())
	q.summaries(projects...)
	q.send(projects)
}
func (q *request) insert(p Project) Project {
	q.need(p.Kind + ":create")
	q.validate(&p, Project{})
	if p.Kind == "group" && !q.user.Admin && q.user.Quota > 0 {
		var n int
		check(q.row("SELECT count(*) FROM projects WHERE owner=$1 AND kind='group'", q.user.ID).Scan(&n))
		require(n < q.user.Quota, "群活码创建额度已用尽")
	}
	r := q.exec("INSERT INTO projects(slug,owner,kind,data,created,updated) VALUES($1,$2,$3,$4,$5,$6) ON CONFLICT(slug) DO NOTHING", p.Slug, q.user.ID, p.Kind, encode(p), q.unix(), q.unix())
	if n, _ := r.RowsAffected(); n != 1 {
		fail(409, "此短码已被使用")
	}
	return q.load(p.Slug)
}
func (q *request) save() {
	q.login()
	var p Project
	decode(q.r, &p)
	if slug := q.r.PathValue("slug"); slug != "" {
		old := q.owned(slug)
		q.need(old.Kind + ":update")
		if p.Disabled != old.Disabled {
			q.need(old.Kind + ":status")
		}
		require(p.Kind == old.Kind && (p.Slug == "" || p.Slug == slug), "无法更改类型或短码")
		if p.Version != old.Version || p.ProjectID != 0 && p.ProjectID != old.ProjectID {
			fail(409, "项目已更新，请刷新后再编辑")
		}
		p.Slug = slug
		q.validate(&p, old)
		q.update(p)
		p = q.load(slug)
	} else {
		p = q.insert(p)
	}
	q.auditTarget = p.Slug
	if q.permitted(p.Kind + ":read") {
		q.summaries(&p)
	}
	q.send(p)
}
func (q *request) update(p Project) {
	q.exec("UPDATE projects SET data=$1,updated=$2,version=version+1 WHERE slug=$3 AND owner=$4", encode(p), q.unix(), p.Slug, q.user.ID)
}
func (q *request) batch() {
	q.login()
	var items []Project
	decode(q.r, &items)
	require(len(items) > 0 && len(items) <= 100, "每批可创建 1 至 100 条")
	for i, p := range items {
		require(p.Kind == "short", "仅支持批量创建短网址")
		items[i] = q.insert(p)
	}
	q.send(items)
}

// Console writes carry both values so deleting and recreating a slug cannot
// make an old dialog valid again. Older API clients may omit the preconditions.
func (q *request) checkRevision(p Project) {
	params, err := url.ParseQuery(q.r.URL.RawQuery)
	require(err == nil, "请求参数格式错误")
	for key, want := range map[string]int{"version": p.Version, "project": p.ProjectID} {
		if values, ok := params[key]; ok && (len(values) != 1 || values[0] != strconv.Itoa(want)) {
			fail(409, "项目已变更，请刷新后重试")
		}
	}
}
func (q *request) remove() {
	q.login()
	p := q.owned(q.r.PathValue("slug"))
	q.need(p.Kind + ":delete")
	q.checkRevision(p)
	var n int
	check(q.row("SELECT count(*) FROM projects WHERE owner=$1 AND data->>'Merge'=$2", q.user.ID, p.Slug).Scan(&n))
	require(n == 0, "请先解除其他群活码对本项目的并流")
	q.exec("DELETE FROM projects WHERE slug=$1", p.Slug)
	q.send(object{})
}
func (q *request) details() {
	q.login()
	p := q.owned(q.r.PathValue("slug"))
	q.checkRevision(p)
	view := q.r.URL.Query().Get("view")
	if view == "stock" {
		q.need("stock:read")
		require(p.Kind == "codes", "仅适用于卡密")
		q.stockPage(p)
		return
	}
	q.need(p.Kind + ":read")
	require(view == "" || view == "visits", "无效的详情类型")
	q.summaries(&p)
	type Visit struct {
		IP, Device, App, Campaign, Target string
		Count                             int
		Last                              int64
	}
	visits := []Visit{}
	rs := q.rows(`SELECT ip,device,app,campaign,target,count(*),max(at) FROM hits WHERE slug=$1 GROUP BY ip,device,app,campaign,target ORDER BY max(at) DESC,max(id) DESC LIMIT 500`, p.Slug)
	for rs.Next() {
		var v Visit
		check(rs.Scan(&v.IP, &v.Device, &v.App, &v.Campaign, &v.Target, &v.Count, &v.Last))
		visits = append(visits, v)
	}
	check(rs.Err())
	data := object{"Project": p, "Visits": visits}
	if p.Kind == "codes" && view == "" && !q.apiKey {
		data["Stock"] = q.stock(p, 0, 0)
	}
	q.send(data)
}
func (q *request) action() {
	q.login()
	p := q.owned(q.r.PathValue("slug"))
	q.checkRevision(p)
	switch q.r.PathValue("op") {
	case "status":
		q.need(p.Kind + ":status")
		var in struct{ Disabled *bool }
		decode(q.r, &in)
		require(in.Disabled != nil, "请明确指定启停状态")
		p.Disabled = *in.Disabled
		q.update(p)
	case "reset":
		q.need(p.Kind + ":reset")
		// An omitted target means a full reset. Explicit null must never clear data.
		in := struct{ Target *string }{new(string)}
		decode(q.r, &in)
		require(in.Target != nil, "目标编号无效")
		target := *in.Target
		if target == "" {
			q.exec("DELETE FROM hits WHERE slug=$1", p.Slug)
			q.exec("DELETE FROM sticky WHERE slug=$1", p.Slug)
			q.exec("UPDATE projects SET cursor=0 WHERE slug=$1", p.Slug)
		} else {
			require(slices.ContainsFunc(p.Targets, func(t Target) bool { return t.ID == target }), "目标不存在")
			q.exec("DELETE FROM exposures WHERE slug=$1 AND target=$2", p.Slug, target)
			q.exec("DELETE FROM sticky WHERE slug=$1 AND target=$2", p.Slug, target)
		}
	case "import", "discard", "edit-code", "clear-stock":
		require(p.Kind == "codes", "仅适用于卡密")
		q.need("stock:" + map[string]string{"import": "import", "discard": "discard", "edit-code": "edit", "clear-stock": "clear"}[q.r.PathValue("op")])
		q.changeStock(p)
	default:
		fail(404, "操作不存在")
	}
	q.send(object{})
}
func (q *request) stats() {
	q.login()
	modules := q.projectKinds("stats")
	type Day struct {
		Date                    string
		Hits, Visitors, Actions int
	}
	days := make([]Day, 30)
	hours := [24]int{}
	for i := range days {
		days[i].Date = q.nowTime.AddDate(0, 0, i-29).Format(time.DateOnly)
	}
	filter := ` FROM hits h JOIN projects p ON p.slug=h.slug WHERE p.owner=$1 AND p.kind=ANY($2::text[]) `
	rs := q.rows("SELECT to_char(day,'YYYY-MM-DD'),count(*),count(DISTINCT ip),count(*) FILTER(WHERE action<>'')"+filter+"AND day>=$3 GROUP BY day", q.user.ID, modules, days[0].Date)
	for rs.Next() {
		var d Day
		check(rs.Scan(&d.Date, &d.Hits, &d.Visitors, &d.Actions))
		for i := range days {
			if days[i].Date == d.Date {
				days[i] = d
			}
		}
	}
	check(rs.Err())
	rs = q.rows("SELECT hour,count(*)"+filter+"AND day=$3 GROUP BY hour", q.user.ID, modules, days[29].Date)
	for rs.Next() {
		var h, n int
		check(rs.Scan(&h, &n))
		hours[h] = n
	}
	check(rs.Err())
	q.send(object{"Days": days, "Hours": hours})
}
