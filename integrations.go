package main

import (
	"bytes"
	"crypto/sha1"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"slices"
	"strings"
	"sync"
	"time"
)

func sendMail(to, subject, body string) error {
	addr, from := os.Getenv("SMTP_ADDR"), os.Getenv("SMTP_FROM")
	if from == "" || strings.ContainsAny(from+to, "\r\n") {
		return fmt.Errorf("invalid mail configuration")
	}
	host, port, e := net.SplitHostPort(addr)
	if e != nil {
		return e
	}
	conn, e := net.DialTimeout("tcp", addr, 6*time.Second)
	if e != nil {
		return e
	}
	defer conn.Close()
	_ = conn.SetDeadline(time.Now().Add(15 * time.Second))
	config := &tls.Config{ServerName: host, MinVersion: tls.VersionTLS12}
	if port == "465" {
		conn = tls.Client(conn, config)
	}
	c, e := smtp.NewClient(conn, host)
	if e != nil {
		return e
	}
	defer c.Close()
	if port != "465" {
		if e = c.StartTLS(config); e != nil {
			return e
		}
	}
	if user := os.Getenv("SMTP_USER"); user != "" {
		if e = c.Auth(smtp.PlainAuth("", user, os.Getenv("SMTP_PASSWORD"), host)); e != nil {
			return e
		}
	}
	if e = c.Mail(from); e != nil {
		return e
	}
	if e = c.Rcpt(to); e != nil {
		return e
	}
	w, e := c.Data()
	if e != nil {
		return e
	}
	if _, e = fmt.Fprintf(w, "From: %s\r\nTo: %s\r\nSubject: %s\r\nMIME-Version: 1.0\r\nContent-Type: text/plain; charset=utf-8\r\n\r\n%s\r\n", from, to, mime.BEncoding.Encode("utf-8", subject), body); e != nil {
		return e
	}
	return w.Close()
}

var client = &http.Client{Timeout: 8 * time.Second, CheckRedirect: func(_ *http.Request, _ []*http.Request) error { return http.ErrUseLastResponse }}

func notify(title string) {
	if dest := os.Getenv("NOTIFY_EMAIL"); dest != "" {
		if sendMail(dest, "引流宝 · 达到阈值", title+" 已达阈值，请检查分配规则。") != nil {
			log.Print("threshold email failed")
		}
	}
	if dest := os.Getenv("NOTIFY_WEBHOOK"); dest != "" {
		var resp *http.Response
		var e error
		msg := title + " 已达阈值，请检查分配规则。"
		switch os.Getenv("NOTIFY_FORMAT") {
		case "serverchan":
			resp, e = client.PostForm(dest, url.Values{"title": {"引流宝 · 达到阈值"}, "desp": {msg}})
		default:
			payload := object{"event": "limit", "title": title}
			switch os.Getenv("NOTIFY_FORMAT") {
			case "wecom":
				payload = object{"msgtype": "text", "text": object{"content": msg}}
			case "bark":
				payload = object{"title": "引流宝 · 达到阈值", "body": msg}
			}
			resp, e = client.Post(dest, "application/json", bytes.NewBufferString(encode(payload)))
		}
		if e != nil {
			log.Print("notification failed")
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode/100 != 2 {
			log.Print("notification rejected")
		}
	}
}

type wechat struct {
	mu     sync.Mutex
	ticket string
	until  int64
}

func wxEnabled() bool { return os.Getenv("WX_APP_ID") != "" && os.Getenv("WX_SECRET") != "" }
func wxCall(path string, values url.Values) (string, int64) {
	resp, e := client.Get("https://api.weixin.qq.com/cgi-bin/" + path + "?" + values.Encode())
	if e != nil {
		fail(502, "无法连接微信接口")
	}
	defer resp.Body.Close()
	var v struct {
		Token   string `json:"access_token"`
		Ticket  string
		Expires int64 `json:"expires_in"`
		ErrCode int
	}
	if json.NewDecoder(io.LimitReader(resp.Body, 65536)).Decode(&v) != nil || v.ErrCode != 0 || v.Expires <= 0 {
		fail(502, "微信授权失败，请检查公众号凭据和服务器 IP 白名单")
	}
	if path == "token" && v.Token != "" {
		return v.Token, v.Expires
	}
	if path == "ticket/getticket" && v.Ticket != "" {
		return v.Ticket, v.Expires
	}
	fail(502, "微信票据缺失")
	return "", 0
}
func (wx *wechat) get(now int64) string {
	wx.mu.Lock()
	defer wx.mu.Unlock()
	if wx.until > now {
		return wx.ticket
	}
	access, ttl := wxCall("token", url.Values{"appid": {os.Getenv("WX_APP_ID")}, "secret": {os.Getenv("WX_SECRET")}, "grant_type": {"client_credential"}})
	ticket, life := wxCall("ticket/getticket", url.Values{"access_token": {access}, "type": {"jsapi"}})
	wx.ticket, wx.until = ticket, now+min(ttl, life)-300
	return ticket
}

// WeChat requires the browser URL verbatim, including query order, without the fragment.
func signWX(ticket, nonce string, now int64, raw string) string {
	page, _, _ := strings.Cut(raw, "#")
	return fmt.Sprintf("%x", sha1.Sum([]byte(fmt.Sprintf("jsapi_ticket=%s&noncestr=%s&timestamp=%d&url=%s", ticket, nonce, now, page))))
}
func (q *request) signature() {
	p := q.load(q.r.PathValue("slug"))
	raw := q.r.URL.Query().Get("url")
	u, e := url.Parse(raw)
	require(wxEnabled() && p.Kind == "share" && !p.Disabled && e == nil && u.User == nil && slices.Contains([]string{q.base, p.Domain, p.Entry, p.Landing}, u.Scheme+"://"+u.Host) && (u.Path == "/s/"+p.Slug || u.Path == "/"+p.Slug), "请检查分享卡片的公开域名与配置")
	q.commit()
	nonce := token(12)
	timestamp := q.unix()
	sig := signWX(q.wx.get(timestamp), nonce, timestamp, raw)
	reply(q.w, object{"appId": os.Getenv("WX_APP_ID"), "timestamp": timestamp, "nonceStr": nonce, "signature": sig})
}

// miniClaim exchanges a one-time mini program login code server-side. A client
// supplied OpenID alone never authorizes a withdrawal.
func (q *request) miniClaim() {
	var in struct{ Code string }
	decode(q.r, &in)
	id, secret := os.Getenv("MINI_APP_ID"), os.Getenv("MINI_SECRET")
	if id == "" || secret == "" {
		fail(503, "小程序尚未配置")
	}
	require(in.Code != "" && len(in.Code) <= 512, "请输入小程序登录凭证")
	q.throttle("mini", 100)
	p := q.load(q.r.PathValue("slug"))
	require(p.Kind == "codes", "卡密项目无效")
	q.commit()
	params := url.Values{"appid": {id}, "secret": {secret}, "js_code": {in.Code}, "grant_type": {"authorization_code"}}
	res, err := client.Get("https://api.weixin.qq.com/sns/jscode2session?" + params.Encode())
	if err != nil {
		fail(502, "小程序登录服务不可用")
	}
	defer res.Body.Close()
	var identity struct {
		OpenID  string
		ErrCode int
	}
	if res.StatusCode != 200 || json.NewDecoder(io.LimitReader(res.Body, 65536)).Decode(&identity) != nil || identity.ErrCode != 0 || identity.OpenID == "" {
		fail(401, "小程序登录失败，请刷新凭证")
	}
	key := digest(id + ":" + identity.OpenID)
	q.begin()
	q.allocateCode("mini:"+key, "wx_"+key[:20])
}
