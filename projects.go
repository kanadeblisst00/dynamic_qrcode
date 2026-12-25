package main

import (
	"bytes"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"image"
	"net"
	"net/http"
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
	ID, Label, Group, URL, Image, Device string
	Disabled                             bool
	Limit, Hits, Actions                 int
	MemberCount                          int    `json:",omitempty"`
	MemberLimit                          int    `json:",omitempty"`
	MemberUpdatedAt                      int64  `json:",omitempty"`
	MemberSource                         string `json:",omitempty"`
	SyncedBy                             string `json:",omitempty"`
	QRUpdatedAt                          int64  `json:",omitempty"`
	QRExpiresAt                          int64  `json:",omitempty"`
	QRNote                               string `json:",omitempty"`
	QRSourceURL                          string `json:",omitempty"`
	QRImageHash                          string `json:",omitempty"`
	QRStyle                              string `json:",omitempty"`
	ExternalKey                          string `json:",omitempty"`
	AutoManaged                          bool   `json:",omitempty"`
}

func (t Target) pendingSync() bool {
	return t.AutoManaged && t.Image == "" && t.URL == ""
}

func (t Target) hasSyncTelemetry() bool {
	return t.ExternalKey != "" || t.SyncedBy != "" || t.MemberUpdatedAt > 0 || t.QRUpdatedAt > 0
}
type Project struct {
	Pool                                                                   []string
	Slug, Kind, Title, Note, Mode, Audience, Fallback, Merge, Hours, Cover string
	Domain, Entry, Landing                                                 string
	Disabled, Sticky, Notify, Tabs                                         bool
	ShowMemberCount                                                        bool   `json:",omitempty"`
	QRStyle                                                                string `json:",omitempty"`
	Expires, Created, Updated                                              int64
	Limit, Version, Hits, Today, Actions                                   int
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

var (
	slugRE         = regexp.MustCompile(`^[a-zA-Z0-9_-]{3,48}$`)
	mediaRE        = regexp.MustCompile(`^/media/[a-f0-9]{32}$`)
	hoursRE        = regexp.MustCompile(`^([01]\d|2[0-3]):[0-5]\d-([01]\d|2[0-3]):[0-5]\d$`)
	reservedSlugs  = []string{"api", "web", "media", "console", "install", "event", "qr", "mcp", "healthz"}
	validModes     = []string{"sequence", "round", "random", "device"}
	validAudiences = []string{"", "wechat", "ios", "android", "mobile", "desktop", "qq", "douyin"}
	validDevices   = []string{"", "iOS", "Android", "Windows", "Mac", "Linux", "Other"}
)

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
func (q *request) verifyAssets(assets map[string]bool, msg string) {
	if len(assets) == 0 {
		return
	}
	ids := make([]string, 0, len(assets))
	for id := range assets {
		ids = append(ids, id)
	}
	var owned int
	check(q.row("SELECT count(*) FROM assets WHERE owner=$1 AND id=ANY($2::text[])", q.user.ID, ids).Scan(&owned))
	require(owned == len(ids), msg)
}
func (p Project) domains() []string { return append([]string{p.Domain, p.Entry, p.Landing}, p.Pool...) }
func (q *request) validate(p *Project, old Project) {
	require(slices.Contains(kinds, p.Kind), "项目类型无效")
	q.allow(p.Kind)
	p.Title = strings.TrimSpace(p.Title)
	require(p.Title != "" && utf8.RuneCountInString(p.Title) <= 100 && len(p.Note) <= 4096, "请填写 100 字以内的标题并检查备注")
	if p.Slug == "" {
		p.Slug = token(4)
	}
	require(slugRE.MatchString(p.Slug) && !slices.Contains(reservedSlugs, p.Slug), "短码需为 3 至 48 位字母、数字、下划线或连字符，且不能是保留名称")
	if p.Mode == "" {
		p.Mode = "sequence"
	}
	require(slices.Contains(validModes, p.Mode), "分配模式无效")
	require(!p.Tabs || p.Kind == "group" || p.Kind == "service", "仅群活码和客服码支持分组标签页")
	require(!p.ShowMemberCount || p.Kind == "group", "仅群活码支持展示群人数")
	p.QRStyle = strings.TrimSpace(p.QRStyle)
	if p.QRStyle == "" && old.Slug != "" && old.QRStyle != "" && isValidQRStyle(old.QRStyle) {
		p.QRStyle = old.QRStyle
	}
	require(isValidQRStyle(p.QRStyle), "二维码样式无效")
	require(p.QRStyle == "" || p.Kind == "group", "仅群活码支持设置二维码样式")
	require(slices.Contains(validAudiences, p.Audience), "访问限制无效")
	require(p.Hours == "" || hoursRE.MatchString(p.Hours), "请使用 09:00-18:00 格式")
	require(len(p.Pool) == 0 || p.Kind == "short" && len(p.Pool) <= 50 && p.Landing == "", "轮询落地域名时请留空固定落地域名")
	for _, domain := range p.domains() {
		require(q.domainAllowed(domain, q.user), "请选择已配置的域名")
	}
	require(p.Fallback == "" || httpURL(p.Fallback), "备用链接无效")
	require(p.Limit >= 0 && p.Expires >= 0, "上限或到期时间无效")
	if !q.user.Admin && q.user.MaxVisits > 0 {
		if p.Limit == 0 {
			p.Limit = q.user.MaxVisits
		}
		require(p.Limit <= q.user.MaxVisits, "总访问上限不能超过用户组限制")
	}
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
	if len(p.Blocked) > 0 {
		blocked := make([]string, 0, len(p.Blocked))
		seenIP := make(map[string]bool, len(p.Blocked))
		for _, rawIP := range p.Blocked {
			ip := net.ParseIP(rawIP)
			require(ip != nil, "黑名单格式错误")
			canon := ip.String()
			if !seenIP[canon] {
				seenIP[canon] = true
				blocked = append(blocked, canon)
			}
		}
		p.Blocked = blocked
	}
	require(len(p.Targets) > 0 || p.Merge != "", "请添加至少一个目标")
	seen := map[string]bool{}
	seenExtKey := map[string]bool{}
	for i := range p.Targets {
		t := &p.Targets[i]
		t.Image = q.picture(t.Image, assets)
		var prev *Target
		if t.ID != "" {
			idx := slices.IndexFunc(old.Targets, func(v Target) bool { return v.ID == t.ID })
			require(idx >= 0 && !seen[t.ID], "无效的目标编号")
			prev = &old.Targets[idx]
		} else {
			t.ID = token(8)
		}
		seen[t.ID] = true
		t.Group = strings.TrimSpace(t.Group)
		t.ExternalKey = strings.TrimSpace(t.ExternalKey)
		require(utf8.RuneCountInString(t.Group) <= 40, "分组名称不能超过 40 字")
		if p.Tabs {
			require(t.Group != "", "开启分组标签页后，请为每个目标填写分组名称")
		}
		require(t.Limit >= 0 && t.MemberLimit >= 0 && t.MemberCount >= 0 && len(t.Label) <= 500, "请检查目标内容及阈值")
		require(len(t.QRNote) <= 500 && len(t.ExternalKey) <= 256 && !hasControlRune(t.ExternalKey) && len(t.QRImageHash) <= 128 && len(t.QRStyle) <= 32 && len(t.SyncedBy) <= 128, "请检查群活码同步字段")
		require(t.MemberSource == "" || t.MemberSource == "memory" || t.MemberSource == "database", "群人数来源字段无效")
		require(t.QRSourceURL == "" || httpURL(t.QRSourceURL), "群二维码原始链接格式无效")
		require(t.MemberUpdatedAt >= 0 && t.QRUpdatedAt >= 0 && t.QRExpiresAt >= 0, "同步时间戳无效")
		if p.Kind != "group" {
			t.MemberCount, t.MemberLimit = 0, 0
			t.MemberUpdatedAt, t.QRUpdatedAt, t.QRExpiresAt = 0, 0, 0
			t.MemberSource, t.SyncedBy = "", ""
			t.QRNote, t.QRSourceURL, t.QRImageHash, t.QRStyle, t.ExternalKey = "", "", "", "", ""
			t.AutoManaged = false
		} else {
			if prev != nil {
				// Preserve server-synced telemetry on full-project console/API edits unless explicitly replaced.
				if t.MemberCount == 0 && t.MemberUpdatedAt == 0 && prev.MemberUpdatedAt > 0 {
					t.MemberCount = prev.MemberCount
					t.MemberUpdatedAt = prev.MemberUpdatedAt
					if t.MemberSource == "" {
						t.MemberSource = prev.MemberSource
					}
				}
				if t.SyncedBy == "" {
					t.SyncedBy = prev.SyncedBy
				}
				if t.ExternalKey == "" {
					t.ExternalKey = prev.ExternalKey
				}
				if !t.AutoManaged && prev.hasSyncTelemetry() {
					t.AutoManaged = prev.AutoManaged
				}
				if t.Image == prev.Image {
					if t.QRUpdatedAt == 0 {
						t.QRUpdatedAt = prev.QRUpdatedAt
					}
					if t.QRExpiresAt == 0 {
						t.QRExpiresAt = prev.QRExpiresAt
					}
					if t.QRNote == "" {
						t.QRNote = prev.QRNote
					}
					if t.QRSourceURL == "" {
						t.QRSourceURL = prev.QRSourceURL
					}
					if t.QRImageHash == "" {
						t.QRImageHash = prev.QRImageHash
					}
					if t.QRStyle == "" {
						t.QRStyle = prev.QRStyle
					}
				} else {
					// Manually replacing the image invalidates the previous auto-synced hash/expiry metadata.
					t.QRImageHash = ""
					t.QRSourceURL = ""
					t.QRStyle = ""
					t.QRExpiresAt = 0
					t.QRNote = ""
					t.QRUpdatedAt = 0
				}
			}
			if t.ExternalKey != "" {
				require(!seenExtKey[t.ExternalKey], "同一项目下不能重复绑定相同的外部群标识")
				seenExtKey[t.ExternalKey] = true
			}
		}
		require(slices.Contains(validDevices, t.Device), "设备类型无效")
		require(t.URL == "" || httpURL(t.URL), "请填写有效的目标链接")
		switch p.Kind {
		case "group":
			require(t.Image != "" || t.URL != "" || t.AutoManaged, "请提供二维码图片或链接，或勾选由插件自动同步")
			if t.Image == "" && t.URL != "" {
				_, err := qrcode.New(t.URL, qrcode.Medium)
				require(err == nil, "链接过长，无法生成二维码")
			}
		case "service":
			require(t.Image != "" || t.URL != "", "请提供二维码图片或链接")
			if t.Image == "" {
				_, err := qrcode.New(t.URL, qrcode.Medium)
				require(err == nil, "链接过长，无法生成二维码")
			}
		default:
			require(t.URL != "", "请提供目标链接")
		}
		t.Hits, t.Actions = 0, 0
	}
	q.verifyAssets(assets, "素材不存在或无权使用")
	p.Owner = q.user.ID
	p.Hits, p.Today, p.Actions = 0, 0, 0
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
		p.Hits, p.Today, p.Actions = 0, 0, 0
		bySlug[p.Slug] = p
		slugs[i] = p.Slug
	}
	rs := q.rows(`SELECT slug, '', count(*), count(*) FILTER (WHERE day=$2), count(*) FILTER (WHERE action<>'')
		FROM hits WHERE slug=ANY($1::text[]) GROUP BY slug
		UNION ALL
		SELECT e.slug, e.target, count(*), 0, count(*) FILTER (WHERE h.action<>'' AND h.target=e.target)
		FROM exposures e JOIN hits h USING(receipt) WHERE e.slug=ANY($1::text[]) GROUP BY e.slug,e.target`, slugs, q.nowTime.Format(time.DateOnly))
	defer rs.Close()
	for rs.Next() {
		var slug, target string
		var hits, today, actions int
		check(rs.Scan(&slug, &target, &hits, &today, &actions))
		p := bySlug[slug]
		if target == "" {
			p.Hits += hits
			p.Today += today
			p.Actions += actions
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
	projects := []*Project{}
	func() {
		rows := q.rows(stmt, args...)
		defer rows.Close()
		for rows.Next() {
			p := q.readProject(rows)
			if q.user.can(p.Kind) {
				projects = append(projects, &p)
			}
		}
		check(rows.Err())
	}()
	q.summaries(projects...)
	q.send(projects)
}
func (q *request) insert(p Project) Project {
	require(slices.Contains(kinds, p.Kind), "项目类型无效")
	q.need(p.Kind + ":create")
	q.validate(&p, Project{})
	if !q.user.Admin && q.user.LinkQuota > 0 {
		var total int
		check(q.row("SELECT count(*) FROM projects WHERE owner=$1", q.user.ID).Scan(&total))
		require(total < q.user.LinkQuota, "创建链接数量已达上限")
	}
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
		retired := q.refreshSyncedQRStyles(&p, old)
		q.update(p)
		q.retireUnreferencedAssets(retired)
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
	q.allow("short")
	q.need("short:create")
	var items []Project
	decode(q.r, &items)
	require(len(items) > 0 && len(items) <= 100, "每批可创建 1 至 100 条")
	for i, p := range items {
		require(p.Kind == "short", "仅支持批量创建短网址")
		items[i] = q.insert(p)
	}
	q.auditTarget = strconv.Itoa(len(items)) + " short"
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
	q.exec("DELETE FROM projects WHERE slug=$1 AND owner=$2", p.Slug, q.user.ID)
	q.send(object{})
}
func (q *request) details() {
	q.login()
	p := q.owned(q.r.PathValue("slug"))
	q.need(p.Kind + ":read")
	q.checkRevision(p)
	view := q.r.URL.Query().Get("view")
	require(view == "" || view == "visits" || view == "project", "无效的详情类型")
	q.summaries(&p)
	if view == "project" {
		q.send(object{"Project": p})
		return
	}
	type Visit struct {
		IP, Province, City, Device, App, Campaign, Target string
		Count                                             int
		Last                                              int64
	}
	visits := []Visit{}
	rs := q.rows(`SELECT ip,province,city,device,app,campaign,target,count(*),max(at) FROM hits WHERE slug=$1 GROUP BY ip,province,city,device,app,campaign,target ORDER BY max(at) DESC,max(id) DESC LIMIT 500`, p.Slug)
	defer rs.Close()
	for rs.Next() {
		var v Visit
		check(rs.Scan(&v.IP, &v.Province, &v.City, &v.Device, &v.App, &v.Campaign, &v.Target, &v.Count, &v.Last))
		visits = append(visits, v)
	}
	check(rs.Err())
	data := object{"Project": p, "Visits": visits}
	q.send(data)
}
func (q *request) action() {
	q.login()
	op := q.r.PathValue("op")
	if op != "status" && op != "reset" {
		fail(404, "操作不存在")
	}
	p := q.owned(q.r.PathValue("slug"))
	q.need(p.Kind + ":" + op)
	q.checkRevision(p)
	switch op {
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
			q.exec("UPDATE sticky SET target=array_to_string(array_remove(string_to_array(target,','),$2),',') WHERE slug=$1 AND $2=ANY(string_to_array(target,','))", p.Slug, target)
			q.exec("DELETE FROM sticky WHERE slug=$1 AND target=''", p.Slug)
		}
	default:
		fail(404, "操作不存在")
	}
	q.send(object{})
}

func (q *request) batchDeleteProjects() {
	q.login()
	var in struct{ Slugs []string }
	decode(q.r, &in)
	slugs := parseUniqueStrings(in.Slugs, 100, "短码不能为空", "请选择 1 至 100 个项目")
	var foundKinds []string
	func() {
		rs := q.rows("SELECT slug,kind FROM projects WHERE owner=$1 AND slug=ANY($2::text[]) FOR NO KEY UPDATE", q.user.ID, slugs)
		defer rs.Close()
		for rs.Next() {
			var slug, kind string
			check(rs.Scan(&slug, &kind))
			foundKinds = append(foundKinds, kind)
		}
		check(rs.Err())
	}()
	require(len(foundKinds) == len(slugs), "部分项目不存在或无权操作")
	for _, kind := range foundKinds {
		q.allow(kind)
		q.need(kind + ":delete")
	}
	var merged int
	check(q.row("SELECT count(*) FROM projects WHERE owner=$1 AND data->>'Merge'=ANY($2::text[]) AND NOT (slug=ANY($2::text[]))", q.user.ID, slugs).Scan(&merged))
	require(merged == 0, "请先解除其他群活码对所选项目的并流")
	res := q.exec("DELETE FROM projects WHERE owner=$1 AND slug=ANY($2::text[])", q.user.ID, slugs)
	n, _ := res.RowsAffected()
	q.auditTarget = strconv.FormatInt(n, 10) + " projects"
	q.send(object{"Deleted": n})
}

type targetSyncInput struct {
	TargetID             string  `json:"TargetID"`
	ExternalKey          string  `json:"ExternalKey"`
	CreateIfMissing      bool    `json:"CreateIfMissing"`
	Label                *string `json:"Label"`
	Group                *string `json:"Group"`
	MemberCount          *int    `json:"MemberCount"`
	MemberLimit          *int    `json:"MemberLimit"`
	MemberSource         string  `json:"MemberSource"`
	QRImageBase64        *string `json:"QRImageBase64"`
	QRURL                *string `json:"QRURL"`
	QRImageHash          *string `json:"QRImageHash"`
	QRNote               *string `json:"QRNote"`
	QRExpiresAt          *int64  `json:"QRExpiresAt"`
	CleanupOldAsset      *bool   `json:"CleanupOldAsset"`
	WorkerID             string  `json:"WorkerID"`
	LeaseEpoch           *int64  `json:"LeaseEpoch"`
	LeaseToken           string  `json:"LeaseToken"`
	AutoCreateClaimToken string  `json:"AutoCreateClaimToken"`
	AutoCreateGroupName  *string `json:"AutoCreateGroupName"`
}

func digestBytes(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

func decodeSyncImage(encoded string) ([]byte, string, string, bool) {
	s := strings.TrimSpace(encoded)
	if s == "" {
		return nil, "", "", false
	}
	if strings.HasPrefix(s, "data:") {
		idx := strings.IndexByte(s, ',')
		if idx < 0 {
			return nil, "", "", false
		}
		s = strings.TrimSpace(s[idx+1:])
	}
	raw, err := base64.StdEncoding.DecodeString(s)
	if err != nil {
		raw, err = base64.RawStdEncoding.DecodeString(s)
		if err != nil {
			return nil, "", "", false
		}
	}
	if len(raw) == 0 || len(raw) > 5<<20 {
		return nil, "", "", false
	}
	mime := http.DetectContentType(raw)
	var ext string
	switch mime {
	case "image/jpeg":
		ext = ".jpg"
	case "image/png":
		ext = ".png"
	case "image/gif":
		ext = ".gif"
	default:
		return nil, "", "", false
	}
	cfg, _, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Width <= 0 || cfg.Height <= 0 || int64(cfg.Width)*int64(cfg.Height) > 16000000 {
		return nil, "", "", false
	}
	if _, _, err := image.Decode(bytes.NewReader(raw)); err != nil {
		return nil, "", "", false
	}
	return raw, mime, ext, true
}

func (q *request) assetExists(assetID string) bool {
	var ok bool
	check(q.row("SELECT EXISTS(SELECT 1 FROM assets WHERE id=$1 AND owner=$2)", assetID, q.user.ID).Scan(&ok))
	return ok
}

func (q *request) retireUnreferencedAssets(assetIDs []string) []string {
	if len(assetIDs) == 0 {
		return nil
	}
	now := q.unix()
	var retired []string
	seen := make(map[string]bool, len(assetIDs))
	for _, assetID := range assetIDs {
		if assetID == "" || seen[assetID] {
			continue
		}
		seen[assetID] = true
		path := "/media/" + assetID
		var used bool
		check(q.row(`SELECT EXISTS(SELECT 1 FROM projects WHERE owner=$1 AND (
			data->>'Cover'=$2 OR EXISTS(
				SELECT 1 FROM jsonb_array_elements(COALESCE(data->'Targets','[]'::jsonb)) AS item WHERE item->>'Image'=$2
			)
		))`, q.user.ID, path).Scan(&used))
		if !used {
			q.exec(`INSERT INTO retired_assets(asset_id,owner,delete_at) VALUES($1,$2,$3)
				ON CONFLICT (asset_id) DO UPDATE SET delete_at=LEAST(retired_assets.delete_at, excluded.delete_at)`,
				assetID, q.user.ID, now+syncAssetGraceSeconds)
			retired = append(retired, assetID)
		}
	}
	return retired
}

// refreshSyncedQRStyles re-renders synced group QR assets immediately when a project's
// QRStyle changes (or a target has an outdated style tag) while preserving QRImageHash.
func (q *request) refreshSyncedQRStyles(p *Project, old Project) []string {
	if p.Kind != "group" || !q.user.can("assets") || !q.permitted("assets:upload") {
		return nil
	}
	wantTag := qrStyleAssetTag(p.QRStyle)
	oldByID := make(map[string]Target, len(old.Targets))
	for _, item := range old.Targets {
		if item.ID != "" {
			oldByID[item.ID] = item
		}
	}
	var retired []string
	for i := range p.Targets {
		t := &p.Targets[i]
		prev, ok := oldByID[t.ID]
		if !ok || t.Image != prev.Image || !mediaRE.MatchString(t.Image) || t.QRSourceURL == "" || t.QRStyle == wantTag {
			continue
		}
		styled, err := encodeStyledGroupQR(t.QRSourceURL, p.QRStyle, defaultGroupQRSize)
		if err != nil {
			continue
		}
		oldAssetID := strings.TrimPrefix(t.Image, "/media/")
		newID := token(16)
		q.exec("INSERT INTO assets(id,owner,name,mime,content) VALUES($1,$2,$3,$4,$5)", newID, q.user.ID, "group-"+t.ID+".png", "image/png", styled)
		t.Image = "/media/" + newID
		t.QRStyle = wantTag
		retired = append(retired, oldAssetID)
	}
	return retired
}

func (q *request) syncTarget() {
	q.login()
	p := q.owned(q.r.PathValue("slug"))
	require(p.Kind == "group", "仅群活码支持目标同步")
	q.need("group:update")
	var in targetSyncInput
	decode(q.r, &in)
	in.TargetID = strings.TrimSpace(in.TargetID)
	in.ExternalKey = validateExternalKey(in.ExternalKey)
	in.MemberSource = strings.TrimSpace(in.MemberSource)
	in.WorkerID = strings.TrimSpace(in.WorkerID)
	in.LeaseToken = strings.TrimSpace(in.LeaseToken)
	in.AutoCreateClaimToken = strings.TrimSpace(in.AutoCreateClaimToken)
	require(len(in.TargetID) <= 64, "目标编号长度超出限制")
	require(len(in.LeaseToken) <= 128 && len(in.AutoCreateClaimToken) <= 128, "同步令牌格式无效")
	if in.MemberCount != nil {
		require(*in.MemberCount >= 0 && *in.MemberCount <= 100000, "群人数取值无效")
		require(in.MemberSource == "memory" || in.MemberSource == "database", "同步群人数时必须指定有效的 MemberSource（memory 或 database）")
	} else {
		require(in.MemberSource == "" || in.MemberSource == "memory" || in.MemberSource == "database", "群人数来源取值无效")
	}
	if in.MemberLimit != nil {
		require(*in.MemberLimit >= 0 && *in.MemberLimit <= 100000, "群人数上限取值无效")
	}
	if in.QRExpiresAt != nil {
		require(*in.QRExpiresAt >= 0, "二维码到期时间无效")
	}
	if in.QRNote != nil {
		require(len(*in.QRNote) <= 500, "有效期说明过长")
	}
	if in.Label != nil {
		require(len(*in.Label) <= 500, "目标名称过长")
	}
	if in.Group != nil {
		require(utf8.RuneCountInString(strings.TrimSpace(*in.Group)) <= 40, "分组名称不能超过 40 字")
	}
	if in.QRImageHash != nil {
		h := strings.TrimSpace(*in.QRImageHash)
		require(len(h) <= 128, "图片哈希长度无效")
	}
	var qrURL string
	if in.QRURL != nil {
		qrURL = strings.TrimSpace(*in.QRURL)
		require(qrURL == "" || httpURL(qrURL), "二维码链接格式无效")
	}
	hasImagePayload := in.QRImageBase64 != nil && strings.TrimSpace(*in.QRImageBase64) != ""
	hasURLPayload := qrURL != ""

	now := q.unix()
	workerDisplay, claim := q.verifySyncCoordination(p, in, now)

	idx, bindCode, bindMsg := inspectTargetBinding(p, in.TargetID, in.ExternalKey)
	if bindCode != "" {
		if bindCode == "target_not_found" {
			fail(404, bindMsg)
		}
		failCode(409, bindCode, bindMsg)
	}

	if claim.alreadyCommit {
		if idx < 0 {
			failCode(409, "claim_invalid", "自动建群目标已不存在，无法重放提交")
		}
		_, _, initLeaseEpoch, initLeaseToken, initLeaseExp := q.finalizeAutoCreateClaim(p, in, p.Targets[idx].ID, claim, now)
		q.auditTarget = p.Slug + "/" + p.Targets[idx].ID
		resp := object{
			"Slug":                p.Slug,
			"ProjectID":           p.ProjectID,
			"Version":             p.Version,
			"Target":              p.Targets[idx],
			"Created":             false,
			"ImageChanged":        false,
			"NeedImageUpload":     false,
			"RetiredOldAsset":     "",
			"MemberCountIgnored":  false,
			"ReachedMemberLimit":  false,
			"AutoCreateCommitted": true,
			"AutoCreateNextIndex": claim.curNext,
			"AutoCreateCount":     claim.curCount,
		}
		if initLeaseEpoch > 0 && initLeaseToken != "" {
			resp["LeaseEpoch"] = initLeaseEpoch
			resp["LeaseToken"] = initLeaseToken
			resp["LeaseExpiresAt"] = initLeaseExp
		}
		q.send(resp)
		return
	}
	if claim.active && idx >= 0 {
		failCode(409, "duplicate_external_key", "该外部群标识已存在于项目中，无法重复作为自动建群结果提交")
	}

	created := false
	if idx < 0 {
		if !in.CreateIfMissing {
			fail(404, "未找到匹配的目标")
		}
		require(len(p.Targets) < 100, "目标数量已达上限")
		require(hasImagePayload || hasURLPayload, "新增目标需要提供二维码图片或链接")
		groupName := ""
		if in.Group != nil {
			groupName = strings.TrimSpace(*in.Group)
		} else if claim.active && claim.groupName != "" {
			groupName = claim.groupName
		}
		if p.Tabs {
			require(groupName != "", "开启分组标签页后，新增目标必须指定分组名称")
		}
		p.Targets = append(p.Targets, Target{
			ID:          token(8),
			Group:       groupName,
			ExternalKey: in.ExternalKey,
			AutoManaged: true,
		})
		idx = len(p.Targets) - 1
		created = true
	}

	t := &p.Targets[idx]
	oldImage := t.Image
	oldAssetID := ""
	if mediaRE.MatchString(oldImage) {
		oldAssetID = strings.TrimPrefix(oldImage, "/media/")
	}
	hasLiveAsset := oldAssetID != "" && q.assetExists(oldAssetID)
	prevMembers := t.MemberCount
	prevLimit := t.MemberLimit

	imageChanged := false
	needImageUpload := false
	desiredStyleTag := qrStyleAssetTag(p.QRStyle)

	switch {
	case hasImagePayload:
		raw, mime, ext, ok := decodeSyncImage(*in.QRImageBase64)
		require(ok, "二维码图片格式无效或超出限制（支持 5 MB 内 JPG/PNG/GIF）")
		sha := digestBytes(raw)
		sameRawHash := !created && hasLiveAsset && t.QRImageHash == sha
		renderURL := qrURL
		if renderURL == "" && sameRawHash {
			renderURL = t.QRSourceURL
		}
		urlChanged := qrURL != "" && t.QRSourceURL != qrURL
		needStyleUpgrade := renderURL != "" && t.QRStyle != desiredStyleTag
		if sameRawHash && !urlChanged && !needStyleUpgrade {
			if qrURL != "" {
				t.QRSourceURL = qrURL
			}
		} else {
			q.allow("assets")
			q.need("assets:upload")
			storedBytes, storedMime, storedExt, storedStyle := raw, mime, ext, ""
			if renderURL != "" {
				if styled, err := encodeStyledGroupQR(renderURL, p.QRStyle, defaultGroupQRSize); err == nil {
					storedBytes, storedMime, storedExt, storedStyle = styled, "image/png", ".png", desiredStyleTag
				}
			}
			newID := token(16)
			q.exec("INSERT INTO assets(id,owner,name,mime,content) VALUES($1,$2,$3,$4,$5)", newID, q.user.ID, "group-"+t.ID+storedExt, storedMime, storedBytes)
			t.Image = "/media/" + newID
			t.QRImageHash = sha
			t.QRStyle = storedStyle
			t.QRUpdatedAt = now
			if qrURL != "" {
				t.QRSourceURL = qrURL
			} else if !sameRawHash {
				t.QRSourceURL = ""
			}
			imageChanged = true
		}
	case hasURLPayload:
		if !created && hasLiveAsset && t.QRSourceURL == qrURL && t.QRStyle == desiredStyleTag {
			// Unchanged source URL with styled live asset; skip regeneration.
		} else {
			q.allow("assets")
			q.need("assets:upload")
			png, err := encodeStyledGroupQR(qrURL, p.QRStyle, defaultGroupQRSize)
			storedStyle := desiredStyleTag
			if err != nil {
				png, err = qrcode.Encode(qrURL, qrcode.Medium, 480)
				require(err == nil, "二维码链接过长，无法生成图片")
				storedStyle = ""
			}
			sha := digestBytes(png)
			newID := token(16)
			q.exec("INSERT INTO assets(id,owner,name,mime,content) VALUES($1,$2,$3,$4,$5)", newID, q.user.ID, "group-"+t.ID+".png", "image/png", png)
			t.Image = "/media/" + newID
			t.QRSourceURL = qrURL
			t.QRImageHash = sha
			t.QRStyle = storedStyle
			t.QRUpdatedAt = now
			imageChanged = true
		}
	default:
		if in.QRImageHash != nil {
			wantHash := strings.TrimSpace(*in.QRImageHash)
			if wantHash != "" && (!hasLiveAsset || t.QRImageHash != wantHash) {
				needImageUpload = true
			}
		}
		if !needImageUpload && !created && hasLiveAsset && t.QRSourceURL != "" && t.QRStyle != desiredStyleTag && q.user.can("assets") && q.permitted("assets:upload") {
			if styled, err := encodeStyledGroupQR(t.QRSourceURL, p.QRStyle, defaultGroupQRSize); err == nil {
				newID := token(16)
				q.exec("INSERT INTO assets(id,owner,name,mime,content) VALUES($1,$2,$3,$4,$5)", newID, q.user.ID, "group-"+t.ID+".png", "image/png", styled)
				t.Image = "/media/" + newID
				t.QRStyle = desiredStyleTag
				imageChanged = true
			}
		}
	}

	if in.ExternalKey != "" {
		t.ExternalKey = in.ExternalKey
	}
	if in.Label != nil {
		label := strings.TrimSpace(*in.Label)
		if label != "" {
			t.Label = label
		}
	}
	if in.Group != nil {
		groupName := strings.TrimSpace(*in.Group)
		if p.Tabs {
			require(groupName != "", "开启分组标签页后，分组名称不能为空")
		}
		t.Group = groupName
	}
	if in.MemberLimit != nil {
		t.MemberLimit = *in.MemberLimit
	}
	memberCountIgnored := false
	syncWarning := ""
	if in.MemberCount != nil {
		staleDBDowngrade := in.MemberSource == "database" &&
			t.MemberUpdatedAt > 0 &&
			t.MemberSource == "memory" &&
			t.MemberLimit > 0 &&
			t.MemberCount >= t.MemberLimit &&
			now-t.MemberUpdatedAt <= 3600 &&
			*in.MemberCount < t.MemberCount
		if staleDBDowngrade {
			memberCountIgnored = true
			syncWarning = "已忽略来自本地数据库缓存的较低群人数，避免将近期已满群误判为未满"
		} else {
			t.MemberCount = *in.MemberCount
			t.MemberUpdatedAt = now
			t.MemberSource = in.MemberSource
		}
	}
	t.SyncedBy = workerDisplay
	if in.QRNote != nil {
		t.QRNote = strings.TrimSpace(*in.QRNote)
	}
	if in.QRExpiresAt != nil {
		t.QRExpiresAt = *in.QRExpiresAt
	}
	t.AutoManaged = true

	// Store clean project payload without computed fields.
	stored := p
	stored.Hits, stored.Today, stored.Actions = 0, 0, 0
	stored.URL = ""
	stored.ProjectID = 0
	for i := range stored.Targets {
		stored.Targets[i].Hits, stored.Targets[i].Actions = 0, 0
	}
	require(len(encode(stored)) <= 256<<10, "项目内容过长，请减少目标或缩短文案")
	q.update(stored)

	autoNextIdx, autoCreatedCnt, initLeaseEpoch, initLeaseToken, initLeaseExp := q.finalizeAutoCreateClaim(p, in, t.ID, claim, now)

	retiredOldAsset := ""
	cleanupOld := in.CleanupOldAsset == nil || *in.CleanupOldAsset
	if cleanupOld && imageChanged && oldAssetID != "" && oldImage != t.Image {
		if retired := q.retireUnreferencedAssets([]string{oldAssetID}); len(retired) > 0 {
			retiredOldAsset = retired[0]
		}
	}

	updated := q.load(p.Slug)
	var synced Target
	for _, item := range updated.Targets {
		if item.ID == t.ID {
			synced = item
			break
		}
	}
	reachedMemberLimit := !memberCountIgnored &&
		in.MemberCount != nil &&
		synced.MemberLimit > 0 &&
		synced.MemberCount >= synced.MemberLimit &&
		(prevLimit == 0 || prevMembers < prevLimit)

	q.auditTarget = updated.Slug + "/" + synced.ID
	resp := object{
		"Slug":               updated.Slug,
		"ProjectID":          updated.ProjectID,
		"Version":            updated.Version,
		"Target":             synced,
		"Created":            created,
		"ImageChanged":       imageChanged,
		"NeedImageUpload":    needImageUpload,
		"RetiredOldAsset":    retiredOldAsset,
		"MemberCountIgnored": memberCountIgnored,
		"ReachedMemberLimit": reachedMemberLimit,
	}
	if syncWarning != "" {
		resp["Warning"] = syncWarning
	}
	if claim.active {
		resp["AutoCreateCommitted"] = true
		resp["AutoCreateNextIndex"] = autoNextIdx
		resp["AutoCreateCount"] = autoCreatedCnt
		if initLeaseEpoch > 0 && initLeaseToken != "" {
			resp["LeaseEpoch"] = initLeaseEpoch
			resp["LeaseToken"] = initLeaseToken
			resp["LeaseExpiresAt"] = initLeaseExp
		}
	}
	q.send(resp)
	if updated.Notify && reachedMemberLimit {
		notifyAsync(updated.Title)
	}
}
