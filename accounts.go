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
	"strings"

	"golang.org/x/crypto/bcrypt"
)

type User struct {
	ID, Team, Quota      int
	Name, Email, Modules string
	Admin, Disabled      bool
	Expires              int64
}
type Team struct {
	ID, Quota     int
	Name, Modules string
	Domains       []string
}
type Settings struct {
	ImageBase, BuyURL string
	Domains           []string
	TeamDomains       map[int][]string
}
type Key struct {
	ID, Name, IP string
	Expires      int64
	Quota, Used  int
}

var kinds = []string{"group", "service", "channel", "short", "shop", "share", "external", "frame", "collection", "codes"}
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
	q.exec("DELETE FROM tokens WHERE expires>0 AND expires<=$1", q.unix())
	q.exec("INSERT INTO tokens(hash,owner,kind,expires) VALUES($1,$2,$3,$4)", digest(t), owner, kind, q.unix()+seconds)
	return t
}
func (q *request) session(id int) {
	q.exec("DELETE FROM tokens WHERE hash=$1 AND kind='session'", digest(q.cookie("ylb")))
	q.setCookie("ylb", q.token("session", id, 86400*7), 86400*7)
}

const selectUsers = `SELECT u.id,u.name,u.email,u.team,u.admin,u.disabled,u.expires,g.modules,g.quota FROM users u JOIN teams g ON g.id=u.team `

type scanner interface{ Scan(...any) error }

func (u *User) read(s scanner) bool {
	return found(s.Scan(&u.ID, &u.Name, &u.Email, &u.Team, &u.Admin, &u.Disabled, &u.Expires, &u.Modules, &u.Quota))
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
		res := q.exec("UPDATE tokens SET used=used+1 WHERE hash=$1 AND (quota=0 OR used<quota)", hash)
		if n, _ := res.RowsAffected(); n != 1 {
			fail(429, "API 额度已用尽")
		}
	}
	return ok
}
func (q *request) login(allowAPI bool) {
	if !q.identify() {
		fail(401, "请重新登录或检查访问凭据")
	}
	if q.apiKey && !allowAPI {
		fail(403, "此操作需要登录控制台")
	}
}
func (q *request) allow(kind string) {
	if !q.user.can(kind) || q.apiKey && (kind != "short" && kind != "channel") {
		fail(403, "无此模块权限")
	}
}
func (q *request) admin() {
	q.login(false)
	if !q.user.Admin {
		fail(403, "需要管理员权限")
	}
}
func (q *request) state() {
	var initialized bool
	check(q.row("SELECT EXISTS(SELECT 1 FROM users)").Scan(&initialized))
	data := object{"Ready": initialized, "BuyURL": q.settings.BuyURL, "Base": q.base, "SetupToken": os.Getenv("SETUP_TOKEN") != "", "SMTP": os.Getenv("SMTP_ADDR") != "", "WeChat": wxEnabled()}
	if q.r.Header.Get("Authorization") == "" && q.identify() {
		data["User"] = q.user
		data["CanGenerateScheme"] = q.user.Admin && os.Getenv("MINI_APP_ID") != "" && os.Getenv("MINI_SECRET") != ""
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
		keys := []Key{}
		rs := q.rows("SELECT substr(hash,1,16),name,ip,expires,quota,used FROM tokens WHERE owner=$1 AND kind='api'", q.user.ID)
		for rs.Next() {
			var k Key
			check(rs.Scan(&k.ID, &k.Name, &k.IP, &k.Expires, &k.Quota, &k.Used))
			keys = append(keys, k)
		}
		check(rs.Err())
		data["Keys"] = keys
	}
	q.send(data)
}
func (q *request) throttle(s string, max int) {
	q.mu.Lock()
	defer q.mu.Unlock()
	if q.unix() >= q.resetAt {
		q.attempts = map[string]int{}
		q.resetAt = q.unix() + 300
	}
	k := s + "|" + ipOf(q.r)
	q.attempts[k]++
	if q.attempts[k] > max {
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
		q.throttle("register", 15)
		res := q.exec("DELETE FROM tokens WHERE kind='invite' AND hash=$1 AND expires>$2", digest(in.Token), q.unix())
		n, _ := res.RowsAffected()
		require(n == 1, "邀请码无效或已过期")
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
			if e := q.mail(registeredEmail, "引流宝 · 重设密码", "请在 15 分钟内打开下面的链接重设密码。\r\n"+q.base+"/#reset/"+t); e != nil {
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
			q.login(false)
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
	q.session(id)
	q.send(object{"ID": id})
}
func (q *request) keys() {
	q.login(false)
	q.allow("api")
	var k Key
	decode(q.r, &k)
	if k.ID != "" {
		q.exec("DELETE FROM tokens WHERE owner=$1 AND kind='api' AND substr(hash,1,16)=$2", q.user.ID, k.ID)
		q.send(object{})
		return
	}
	require(k.Name != "" && len(k.Name) <= 100 && k.Quota >= 0 && (k.Expires == 0 || k.Expires > q.unix()) && (k.IP == "" || net.ParseIP(k.IP) != nil), "请检查名称、额度、到期时间和 IP 地址")
	if k.IP != "" {
		k.IP = net.ParseIP(k.IP).String()
	}
	t := token(32)
	q.exec("INSERT INTO tokens(hash,kind,owner,name,quota,expires,ip) VALUES($1,'api',$2,$3,$4,$5,$6)", digest(t), q.user.ID, k.Name, k.Quota, k.Expires, k.IP)
	q.send(object{"Token": t})
}
func (q *request) adminData() {
	q.admin()
	users := []User{}
	teams := []Team{}
	rs := q.rows(selectUsers + "ORDER BY u.id")
	for rs.Next() {
		var u User
		u.read(rs)
		users = append(users, u)
	}
	check(rs.Err())
	rs = q.rows("SELECT id,name,modules,quota FROM teams ORDER BY id")
	for rs.Next() {
		var t Team
		check(rs.Scan(&t.ID, &t.Name, &t.Modules, &t.Quota))
		t.Domains = q.settings.TeamDomains[t.ID]
		teams = append(teams, t)
	}
	check(rs.Err())
	q.send(object{"Users": users, "Teams": teams})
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
	case "invite":
		q.send(object{"Token": q.token("invite", q.user.ID, 7*86400)})
		return
	case "settings":
		require(in.Settings != nil, "请提交系统设置")
		s := *in.Settings
		require(s.ImageBase == "" || origin(s.ImageBase), "图片域名只能包含协议、主机和端口")
		require(s.BuyURL == "" || httpURL(s.BuyURL), "请填写完整的购买链接")
		require(len(s.Domains) <= 100, "域名数量过多")
		s.TeamDomains = q.settings.TeamDomains
		for id, domains := range s.TeamDomains {
			s.TeamDomains[id] = slices.DeleteFunc(domains, func(d string) bool { return !slices.Contains(s.Domains, d) })
		}
		for _, old := range q.settings.Domains {
			if !slices.Contains(s.Domains, old) {
				var used bool
				check(q.row("SELECT EXISTS(SELECT 1 FROM projects WHERE $1::text IN(data->>'Domain',data->>'Entry',data->>'Landing') OR jsonb_exists(data->'Pool',$1::text))", old).Scan(&used))
				require(!used, "域名仍被项目使用，请先更换项目域名")
			}
		}
		for _, d := range s.Domains {
			require(origin(d) && len(d) < 512, "域名请填写含协议且不带路径的地址")
		}
		q.exec("UPDATE settings SET data=$1 WHERE id=1", encode(s))
	case "user":
		var n int
		check(q.row("SELECT count(*) FROM teams WHERE id=$1", u.Team).Scan(&n))
		require(n == 1, "用户组不存在")
		if u.ID == 0 {
			q.newUser(u.Name, u.Email, in.Password, false, u.Disabled, u.Team, u.Expires)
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
		require(u.ID != q.user.ID, "不能删除自己的账号")
		q.exec("DELETE FROM users WHERE id=$1 AND NOT admin", u.ID)
	case "team":
		for _, k := range strings.Split(t.Modules, ",") {
			require(k == "" || slices.Contains(kinds, k) || k == "api" || k == "assets", "无效的模块权限")
		}
		require(t.Quota >= 0 && strings.TrimSpace(t.Name) != "", "请检查名称及额度")
		var n int
		check(q.row("SELECT count(*) FROM teams WHERE name=$1 AND id<>$2", t.Name, t.ID).Scan(&n))
		require(n == 0, "用户组重名")
		if t.ID == 0 {
			check(q.row("INSERT INTO teams(name,modules,quota) VALUES($1,$2,$3) RETURNING id", t.Name, t.Modules, t.Quota).Scan(&t.ID))
		} else {
			updated := q.exec("UPDATE teams SET name=$1,modules=$2,quota=$3 WHERE id=$4", t.Name, t.Modules, t.Quota, t.ID)
			if n, _ := updated.RowsAffected(); n != 1 {
				fail(404, "用户组不存在")
			}
		}
		for _, d := range t.Domains {
			require(slices.Contains(q.settings.Domains, d), "无效的授权域名")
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
		var n int
		check(q.row("SELECT count(*) FROM users WHERE team=$1", t.ID).Scan(&n))
		require(t.ID != 1 && n == 0, "默认组或有成员的组不能删除")
		q.exec("DELETE FROM teams WHERE id=$1", t.ID)
		delete(q.settings.TeamDomains, t.ID)
		q.exec("UPDATE settings SET data=$1 WHERE id=1", encode(q.settings))
	default:
		fail(404, "操作不存在")
	}
	q.send(object{})
}
