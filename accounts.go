package main

import (
	"crypto/subtle"
	"net"
	"net/http"
	"net/mail"
	"net/url"
	"os"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID, Team, Quota, LinkQuota, MaxVisits int
	Name, Email, Modules                  string
	Admin, Disabled                       bool
	Expires                               int64
}
type Team struct {
	ID, Quota, LinkQuota, MaxVisits int
	Name, Modules                   string
	Domains                         []string
}
type Settings struct {
	ImageBase     string
	AllowRegister bool
	Domains       []string
	TeamDomains   map[int][]string
}
type Key struct {
	ID, Name, IP string
	Expires      int64
	Quota, Used  int
	Scopes       ScopeList `json:",omitempty"`
	Parent       string    `json:",omitempty"`
}

var kinds = []string{"group", "service", "channel", "short"}
var username = regexp.MustCompile(`^[\p{L}\p{N}_.-]{2,32}$`)

func (u User) can(k string) bool { return u.Admin || slices.Contains(strings.Split(u.Modules, ","), k) }
func (q *request) cookie(name string) string {
	if c, e := q.r.Cookie(name); e == nil {
		return c.Value
	}
	return ""
}
func (q *request) setCookie(name, value string, ttl int) {
	http.SetCookie(q.w, &http.Cookie{Name: name, Value: value, Path: "/", HttpOnly: true, Secure: strings.HasPrefix(q.base, "https://"), SameSite: http.SameSiteLaxMode, MaxAge: ttl})
}
func (q *request) token(kind string, owner int, seconds int64) string {
	t := token(32)
	q.exec("DELETE FROM tokens WHERE owner=$1 AND expires>0 AND expires<=$2", owner, q.unix())
	q.exec("INSERT INTO tokens(hash,owner,kind,expires) VALUES($1,$2,$3,$4)", digest(t), owner, kind, q.unix()+seconds)
	return t
}
func (q *request) session(id int) {
	q.exec("DELETE FROM tokens WHERE hash=$1 AND kind='session'", digest(q.cookie("ylb")))
	q.setCookie("ylb", q.token("session", id, 86400*7), 86400*7)
}

const selectUsers = `SELECT u.id,u.name,u.email,u.team,u.admin,u.disabled,u.expires,g.modules,g.quota,g.link_quota,g.max_visits FROM users u JOIN teams g ON g.id=u.team `

type scanner interface{ Scan(...any) error }

func (u *User) read(s scanner) bool {
	return found(s.Scan(&u.ID, &u.Name, &u.Email, &u.Team, &u.Admin, &u.Disabled, &u.Expires, &u.Modules, &u.Quota, &u.LinkQuota, &u.MaxVisits))
}
func (q *request) identify() bool {
	kind, t := "session", q.cookie("ylb")
	if h := q.r.Header.Get("Authorization"); h != "" {
		if !strings.HasPrefix(h, "Bearer ") {
			return false
		}
		kind, t, q.apiKey = "api", strings.TrimPrefix(h, "Bearer "), true
	}
	if t == "" {
		return false
	}
	hash := digest(t)
	stmt := selectUsers + `JOIN tokens t ON t.owner=u.id WHERE t.kind=$1 AND t.hash=$2 AND (t.expires=0 OR t.expires>$3) AND (t.ip='' OR t.ip=$4) AND NOT u.disabled AND (u.expires=0 OR u.expires>$5)`
	// Serialize quota checks and changes to related projects/assets per owner.
	if q.r.Method != http.MethodGet {
		stmt += " FOR NO KEY UPDATE OF u"
	}
	ok := q.user.read(q.row(stmt, kind, hash, q.unix(), ipOf(q.r), q.unix()))
	if ok && q.apiKey {
		if !q.user.can("api") {
			return false
		}
		q.useKey(hash)
	}
	return ok
}
func (q *request) login() {
	if !q.identify() {
		fail(401, "请重新登录或检查访问凭据")
	}
}
func (q *request) allow(kind string) {
	if !q.user.can(kind) {
		fail(403, "无此模块权限")
	}
}
func (q *request) admin() {
	q.login()
	if !q.user.Admin {
		fail(403, "需要管理员权限")
	}
}
func (q *request) state() {
	var initialized bool
	check(q.row("SELECT EXISTS(SELECT 1 FROM users)").Scan(&initialized))
	data := object{"Ready": initialized, "AllowRegister": q.settings.AllowRegister, "Base": q.base, "SetupToken": os.Getenv("SETUP_TOKEN") != "", "SMTP": os.Getenv("SMTP_ADDR") != "", "GeoDB": q.geo != nil}
	if q.r.Header.Get("Authorization") == "" && q.identify() {
		data["User"] = q.user
		settings := q.settings
		if !q.user.Admin {
			settings.TeamDomains = nil
			settings.Domains = nil
			for _, d := range q.settings.Domains {
				if q.domainAllowed(d, q.user) {
					settings.Domains = append(settings.Domains, d)
				}
			}
		}
		data["Settings"] = settings
		if q.user.can("api") {
			data["Keys"] = q.keyList()
			data["Grants"] = q.user.grants()
		}

	}
	q.send(data)
}
func (q *request) throttle(s string, max int) {
	now := q.unix()
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.attempts == nil {
		q.attempts = make(map[string]attemptEntry)
	}
	if len(q.attempts) >= 10000 {
		for key, entry := range q.attempts {
			if now >= entry.resetAt {
				delete(q.attempts, key)
			}
		}
		if len(q.attempts) >= 10000 {
			for key := range q.attempts {
				delete(q.attempts, key)
				if len(q.attempts) < 8000 {
					break
				}
			}
		}
	}
	k := s + "|" + ipOf(q.r)
	entry := q.attempts[k]
	if now >= entry.resetAt {
		entry = attemptEntry{count: 0, resetAt: now + 300}
	}
	entry.count++
	q.attempts[k] = entry
	if entry.count > max {
		fail(429, "尝试过于频繁，请稍后再试")
	}
}
func (q *request) newUser(name, email, pass string, admin, disabled bool, team int, expires int64) int {
	require(username.MatchString(name), "账号应为 2 至 32 个文字、数字、点、下划线或短横线")
	validateEmail(email)
	var used bool
	check(q.row("SELECT EXISTS(SELECT 1 FROM users WHERE lower(name)=lower($1) OR lower(email)=lower($2))", name, email).Scan(&used))
	require(!used, "账号或邮箱已被使用")
	var id int
	check(q.row("INSERT INTO users(name,email,hash,admin,disabled,team,expires) VALUES($1,$2,$3,$4,$5,$6,$7) RETURNING id", name, email, password(pass), admin, disabled, team, expires).Scan(&id))
	return id
}
func validateEmail(email string) {
	m, e := mail.ParseAddress(email)
	require(e == nil && m.Address == email && !strings.ContainsAny(email, "\r\n"), "邮箱格式不正确")
}
func (q *request) auth() {
	var in struct{ Name, Password, Current, Email, Token string }
	decode(q.r, &in)
	in.Name = strings.TrimSpace(in.Name)
	in.Email = strings.TrimSpace(in.Email)
	op := q.r.PathValue("op")
	if q.r.Header.Get("Authorization") != "" && op != "password" {
		fail(403, "身份验证流程不接受 API 密钥")
	}
	var id int
	switch op {
	case "setup":
		var count int
		check(q.row("SELECT count(*) FROM users").Scan(&count))
		require(count == 0, "初始化已完成")
		q.throttle("setup", 15)
		if secret := os.Getenv("SETUP_TOKEN"); secret != "" {
			require(subtle.ConstantTimeCompare([]byte(secret), []byte(in.Token)) == 1, "初始化口令不正确")
		} else {
			u, _ := url.Parse(q.base)
			host, err := url.Parse("http://" + q.r.Host)
			require(err == nil && net.ParseIP(ipOf(q.r)).IsLoopback() && isLocalURL(u) && isLocalURL(host) && host.Port() == u.Port(), "首次远程部署请设置 SETUP_TOKEN，或通过本机地址完成初始化")
		}
		id = q.newUser(in.Name, in.Email, in.Password, true, false, 1, 0)
	case "register":
		if !q.settings.AllowRegister {
			fail(403, "当前未开放用户注册")
		}
		q.throttle("register", 15)
		id = q.newUser(in.Name, in.Email, in.Password, false, false, 1, 0)
	case "login":
		q.throttle("login", 30)
		var hash string
		ok := found(q.row("SELECT id,hash FROM users WHERE lower(name)=lower($1) AND NOT disabled AND (expires=0 OR expires>$2) FOR SHARE", in.Name, q.unix()).Scan(&id, &hash))
		if !ok || bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Password)) != nil {
			fail(401, "账号或密码错误，或账号不可用")
		}
	case "logout":
		q.exec("DELETE FROM tokens WHERE kind='session' AND hash=$1", digest(q.cookie("ylb")))
		q.setCookie("ylb", "", -1)
		q.send(object{})
		return
	case "forgot":
		q.throttle("forgot", 6)
		if os.Getenv("SMTP_ADDR") == "" {
			fail(503, "邮件服务尚未配置，请联系管理员")
		}
		var registeredEmail string
		if found(q.row("SELECT id,email FROM users WHERE lower(email)=lower($1) AND NOT disabled FOR UPDATE", in.Email).Scan(&id, &registeredEmail)) {
			q.exec("DELETE FROM tokens WHERE owner=$1 AND kind='reset'", id)
			t := q.token("reset", id, 900)
			q.commit()
			if e := q.mail(registeredEmail, "码枢 · 重设密码", "请在 15 分钟内打开下面的链接重设密码。\r\n"+q.base+"/#reset/"+t); e != nil {
				_, _ = q.db.Exec("DELETE FROM tokens WHERE hash=$1", digest(t))
				fail(502, "邮件服务器未确认接收，请联系管理员检查 SMTP")
			}
		} else {
			q.commit()
		}
		reply(q.w, object{"Message": "若邮箱已注册，请查收重置链接，15 分钟内有效。"})
		return
	case "reset", "password":
		if op == "reset" {
			q.throttle("reset", 12)
			require(found(q.row("DELETE FROM tokens WHERE hash=$1 AND kind='reset' AND expires>$2 RETURNING owner", digest(in.Token), q.unix()).Scan(&id)), "重置链接无效或已过期")
		} else {
			q.login()
			q.need("account:password")
			id = q.user.ID
			var hash string
			check(q.row("SELECT hash FROM users WHERE id=$1", id).Scan(&hash))
			require(bcrypt.CompareHashAndPassword([]byte(hash), []byte(in.Current)) == nil, "原密码错误")
		}
		q.exec("UPDATE users SET hash=$1 WHERE id=$2", password(in.Password), id)
		q.exec("DELETE FROM tokens WHERE owner=$1", id)
	default:
		fail(404, "操作不存在")
	}
	if !q.apiKey {
		q.session(id)
	}
	q.send(object{"ID": id})
}
func (q *request) adminData() {
	q.admin()
	if !q.permitted("users:read") && !q.permitted("groups:read") {
		fail(403, "没有成员或用户组读取权限")
	}
	data := object{}
	if q.permitted("users:read") {
		users := []User{}
		func() {
			rs := q.rows(selectUsers + "ORDER BY u.id")
			defer rs.Close()
			for rs.Next() {
				var u User
				u.read(rs)
				users = append(users, u)
			}
			check(rs.Err())
		}()
		data["Users"] = users

		userStats := map[string]object{}
		for _, u := range users {
			userStats[strconv.Itoa(u.ID)] = object{"Projects": 0, "ActiveProjects": 0, "Hits": 0, "Today": 0, "Assets": 0}
		}
		func() {
			rsProj := q.rows("SELECT owner,count(*),count(*) FILTER (WHERE "+activeProjectSQL("", "$1")+") FROM projects GROUP BY owner", q.unix())
			defer rsProj.Close()
			for rsProj.Next() {
				var uid, total, active int
				check(rsProj.Scan(&uid, &total, &active))
				if m, ok := userStats[strconv.Itoa(uid)]; ok {
					m["Projects"] = total
					m["ActiveProjects"] = active
				}
			}
			check(rsProj.Err())
		}()
		func() {
			rsHits := q.rows("SELECT p.owner,count(*),count(*) FILTER (WHERE h.day=$1) FROM hits h JOIN projects p ON p.slug=h.slug GROUP BY p.owner", q.nowTime.Format(time.DateOnly))
			defer rsHits.Close()
			for rsHits.Next() {
				var uid, hits, today int
				check(rsHits.Scan(&uid, &hits, &today))
				if m, ok := userStats[strconv.Itoa(uid)]; ok {
					m["Hits"] = hits
					m["Today"] = today
				}
			}
			check(rsHits.Err())
		}()
		func() {
			rsAssets := q.rows("SELECT a.owner,count(*) FROM assets a WHERE NOT EXISTS(SELECT 1 FROM retired_assets r WHERE r.asset_id=a.id) GROUP BY a.owner")
			defer rsAssets.Close()
			for rsAssets.Next() {
				var uid, count int
				check(rsAssets.Scan(&uid, &count))
				if m, ok := userStats[strconv.Itoa(uid)]; ok {
					m["Assets"] = count
				}
			}
			check(rsAssets.Err())
		}()
		data["UserStats"] = userStats
	}
	if q.permitted("groups:read") {
		teams := []Team{}
		func() {
			rs := q.rows("SELECT id,name,modules,quota,link_quota,max_visits FROM teams ORDER BY id")
			defer rs.Close()
			for rs.Next() {
				var t Team
				check(rs.Scan(&t.ID, &t.Name, &t.Modules, &t.Quota, &t.LinkQuota, &t.MaxVisits))
				t.Domains = q.settings.TeamDomains[t.ID]
				teams = append(teams, t)
			}
			check(rs.Err())
		}()
		data["Teams"] = teams
	}
	q.send(data)
}
func (q *request) manage() {
	q.admin()
	var in struct {
		User     User
		Password string
		Team     Team
		Settings *Settings
	}
	decode(q.r, &in)
	u, t := in.User, in.Team
	switch q.r.PathValue("op") {
	case "settings":
		q.need("settings:write")
		require(in.Settings != nil, "请提交系统设置")
		s := *in.Settings
		require(s.ImageBase == "" || origin(s.ImageBase), "图片域名只能包含协议、主机和端口")
		require(len(s.Domains) <= 100, "域名数量过多")
		dedup := make([]string, 0, len(s.Domains))
		seenDomain := make(map[string]bool, len(s.Domains))
		for _, d := range s.Domains {
			require(origin(d) && len(d) < 512, "域名请填写含协议且不带路径的地址")
			if !seenDomain[d] {
				seenDomain[d] = true
				dedup = append(dedup, d)
			}
		}
		s.Domains = dedup
		for _, old := range q.settings.Domains {
			if !slices.Contains(s.Domains, old) {
				var used bool
				check(q.row("SELECT EXISTS(SELECT 1 FROM projects WHERE $1::text IN(data->>'Domain',data->>'Entry',data->>'Landing') OR jsonb_exists(data->'Pool',$1::text))", old).Scan(&used))
				require(!used, "域名仍被项目使用，请先更换项目域名")
			}
		}
		if len(q.settings.TeamDomains) > 0 {
			s.TeamDomains = make(map[int][]string, len(q.settings.TeamDomains))
			for id, domains := range q.settings.TeamDomains {
				filtered := make([]string, 0, len(domains))
				for _, d := range domains {
					if slices.Contains(s.Domains, d) {
						filtered = append(filtered, d)
					}
				}
				s.TeamDomains[id] = filtered
			}
		}
		q.exec("UPDATE settings SET data=$1 WHERE id=1", encode(s))
	case "user":
		if u.ID == 0 {
			q.need("users:create")
		} else {
			q.need("users:update")
		}
		require(u.Expires >= 0, "到期时间无效")
		var n int
		check(q.row("SELECT count(*) FROM teams WHERE id=$1", u.Team).Scan(&n))
		require(n == 1, "用户组不存在")
		if u.ID == 0 {
			u.ID = q.newUser(u.Name, u.Email, in.Password, false, u.Disabled, u.Team, u.Expires)
		} else {
			require(u.ID != q.user.ID, "不能在此修改自己的账号")
			validateEmail(u.Email)
			check(q.row("SELECT count(*) FROM users WHERE lower(email)=lower($1) AND id<>$2", u.Email, u.ID).Scan(&n))
			require(n == 0, "邮箱已被占用")
			updated := q.exec("UPDATE users SET disabled=$1,team=$2,expires=$3,email=$4 WHERE id=$5 AND NOT admin", u.Disabled, u.Team, u.Expires, u.Email, u.ID)
			if n, _ := updated.RowsAffected(); n != 1 {
				fail(404, "成员不存在或不可修改")
			}
			if in.Password != "" {
				q.exec("UPDATE users SET hash=$1 WHERE id=$2 AND NOT admin", password(in.Password), u.ID)
			}
			q.exec("DELETE FROM tokens WHERE owner=$1", u.ID)
		}
	case "delete-user":
		q.need("users:delete")
		require(u.ID != q.user.ID, "不能删除自己的账号")
		res := q.exec("DELETE FROM users WHERE id=$1 AND NOT admin", u.ID)
		if n, _ := res.RowsAffected(); n != 1 {
			fail(404, "成员不存在或不可删除")
		}
	case "team":
		if t.ID == 0 {
			q.need("groups:create")
		} else {
			q.need("groups:update")
		}
		for _, k := range strings.Split(t.Modules, ",") {
			require(k == "" || slices.Contains(kinds, k) || k == "api" || k == "assets", "无效的模块权限")
		}
		t.Name = strings.TrimSpace(t.Name)
		require(t.Quota >= 0 && t.LinkQuota >= 0 && t.MaxVisits >= 0 && t.Name != "" && utf8.RuneCountInString(t.Name) <= 64, "请检查名称及额度")
		var n int
		check(q.row("SELECT count(*) FROM teams WHERE name=$1 AND id<>$2", t.Name, t.ID).Scan(&n))
		require(n == 0, "用户组重名")
		if t.ID == 0 {
			check(q.row("INSERT INTO teams(name,modules,quota,link_quota,max_visits) VALUES($1,$2,$3,$4,$5) RETURNING id", t.Name, t.Modules, t.Quota, t.LinkQuota, t.MaxVisits).Scan(&t.ID))
		} else {
			updated := q.exec("UPDATE teams SET name=$1,modules=$2,quota=$3,link_quota=$4,max_visits=$5 WHERE id=$6", t.Name, t.Modules, t.Quota, t.LinkQuota, t.MaxVisits, t.ID)
			if n, _ := updated.RowsAffected(); n != 1 {
				fail(404, "用户组不存在")
			}
		}
		if t.Domains != nil {
			dedup := make([]string, 0, len(t.Domains))
			seenDomain := make(map[string]bool, len(t.Domains))
			for _, d := range t.Domains {
				require(slices.Contains(q.settings.Domains, d), "无效的授权域名")
				if !seenDomain[d] {
					seenDomain[d] = true
					dedup = append(dedup, d)
				}
			}
			t.Domains = dedup
		}
		if q.settings.TeamDomains == nil {
			q.settings.TeamDomains = map[int][]string{}
		}
		if t.Domains == nil {
			delete(q.settings.TeamDomains, t.ID)
		} else {
			q.settings.TeamDomains[t.ID] = t.Domains
		}
		q.exec("UPDATE settings SET data=$1 WHERE id=1", encode(q.settings))
	case "delete-team":
		q.need("groups:delete")
		var n int
		check(q.row("SELECT count(*) FROM users WHERE team=$1", t.ID).Scan(&n))
		require(t.ID != 1 && n == 0, "默认组或有成员的组不能删除")
		res := q.exec("DELETE FROM teams WHERE id=$1", t.ID)
		if rows, _ := res.RowsAffected(); rows != 1 {
			fail(404, "用户组不存在")
		}
		delete(q.settings.TeamDomains, t.ID)
		q.exec("UPDATE settings SET data=$1 WHERE id=1", encode(q.settings))
	default:
		fail(404, "操作不存在")
	}
	var target int
	switch q.r.PathValue("op") {
	case "user", "delete-user":
		target = u.ID
	case "team", "delete-team":
		target = t.ID
	}
	if q.apiKey && target != 0 {
		q.auditTarget = strconv.Itoa(target)
		q.send(object{"ID": target})
		return
	}
	q.send(object{})
}

func (q *request) batchDeleteUsers() {
	q.admin()
	q.need("users:delete")
	var in struct{ IDs []int }
	decode(q.r, &in)
	ids := parseIDs(in.IDs, 100, "请选择 1 至 100 位成员")
	require(!slices.Contains(ids, int64(q.user.ID)), "不能删除自己的账号")
	var hasAdmin bool
	check(q.row("SELECT EXISTS(SELECT 1 FROM users WHERE id=ANY($1::bigint[]) AND admin)", ids).Scan(&hasAdmin))
	require(!hasAdmin, "不能删除管理员账号")
	res := q.exec("DELETE FROM users WHERE id=ANY($1::bigint[]) AND NOT admin", ids)
	n, _ := res.RowsAffected()
	q.auditTarget = strconv.FormatInt(n, 10) + " users"
	q.send(object{"Deleted": n})
}

func (q *request) account() {
	q.login()
	q.need("account:read")
	domains := []string{}
	for _, d := range q.settings.Domains {
		if q.domainAllowed(d, q.user) {
			domains = append(domains, d)
		}
	}
	scopes := q.scopes
	if !q.apiKey {
		scopes = q.user.grants()
	}
	q.send(object{"User": q.user, "Domains": domains, "Scopes": scopes})
}
func (q *request) getSettings() {
	q.admin()
	q.need("settings:read")
	q.send(q.settings)
}
func (q *request) keyList() []Key {
	keys := []Key{}
	rs := q.rows(`SELECT substr(hash,1,16),name,ip,expires,quota,used,coalesce(array_to_string(scopes,','),'legacy'),coalesce(substr(parent_hash,1,16),'')
 FROM tokens WHERE owner=$1 AND kind='api' AND ($2='' OR parent_hash=$2) ORDER BY name,hash`, q.user.ID, q.keyHash)
	defer rs.Close()
	for rs.Next() {
		var k Key
		var raw string
		check(rs.Scan(&k.ID, &k.Name, &k.IP, &k.Expires, &k.Quota, &k.Used, &raw, &k.Parent))
		k.Scopes = strings.Split(raw, ",")
		if raw == "legacy" {
			k.Scopes = legacyScopes(q.user)
		}
		keys = append(keys, k)
	}
	check(rs.Err())
	return keys
}
func (q *request) listKeys() {
	q.login()
	q.allow("api")
	q.need("keys:read")
	q.send(q.keyList())
}
func (q *request) keys() {
	q.login()
	q.allow("api")
	var k Key
	decode(q.r, &k)
	edit := q.r.Method == "PUT"
	require(!edit || k.ID != "", "请选择密钥")
	var hash, parent string
	if k.ID != "" {
		if edit {
			q.need("keys:update")
		} else {
			q.need("keys:revoke")
			q.auditAction = "revoke"
			require(k.Name == "" && k.Scopes == nil && k.IP == "" && k.Quota == 0 && k.Expires == 0 && k.Parent == "" && k.Used == 0, "撤销仅需 ID，修改请使用 PUT")
		}
		if !found(q.row(`SELECT hash,coalesce(parent_hash,'') FROM tokens WHERE owner=$1 AND kind='api' AND substr(hash,1,16)=$2 AND ($3='' OR parent_hash=$3) FOR UPDATE`, q.user.ID, k.ID, q.keyHash).Scan(&hash, &parent)) {
			fail(404, "密钥不存在")
		}
		q.auditTarget = k.ID
		if !edit {
			q.exec("DELETE FROM tokens WHERE hash=$1", hash)
			q.send(object{})
			return
		}
	} else {
		q.need("keys:create")
		q.auditAction = "create"
		parent = q.keyHash
	}
	k.Name = strings.TrimSpace(k.Name)
	require(k.Name != "" && len(k.Name) <= 100 && k.Quota >= 0 && (k.Expires == 0 || k.Expires > q.unix()) && (k.IP == "" || net.ParseIP(k.IP) != nil), "请检查名称、额度、到期时间和 IP 地址")
	if k.IP != "" {
		k.IP = net.ParseIP(k.IP).String()
	}
	if k.Scopes == nil && !edit && !q.apiKey {
		k.Scopes = legacyScopes(q.user)
	}
	grants := q.user.grants()
	require(len(k.Scopes) > 0 && len(k.Scopes) <= len(grants), "请至少选择一项有效权限")
	for i, s := range k.Scopes {
		if !slices.Contains(grants, s) || !q.permitted(s) || parent != "" && strings.HasPrefix(s, "keys:") {
			fail(403, "不能授予此权限")
		}
		require(!slices.Contains(k.Scopes[:i], s), "权限重复")
	}
	if parent != "" {
		var raw string
		check(q.row("SELECT COALESCE(array_to_string(scopes,','),'') FROM tokens WHERE hash=$1", parent).Scan(&raw))
		allowed := strings.Split(raw, ",")
		for _, s := range k.Scopes {
			if !slices.Contains(allowed, s) {
				fail(403, "不能超出上级密钥权限")
			}
		}
	}
	if edit {
		q.exec("UPDATE tokens SET name=$2,quota=$3,expires=$4,ip=$5,scopes=$6 WHERE hash=$1", hash, k.Name, k.Quota, k.Expires, k.IP, k.Scopes)
		// Never leave delegated grants valid after the issuing key changes.
		q.exec("DELETE FROM tokens WHERE parent_hash=$1", hash)
		q.send(object{})
		return
	}
	t := token(32)
	hash = digest(t)
	q.auditTarget = hash[:16]
	q.exec("INSERT INTO tokens(hash,kind,owner,name,quota,expires,ip,scopes,parent_hash) VALUES($1,'api',$2,$3,$4,$5,$6,$7,NULLIF($8,''))", hash, q.user.ID, k.Name, k.Quota, k.Expires, k.IP, k.Scopes, parent)
	q.send(object{"Token": t, "ID": q.auditTarget})
}
