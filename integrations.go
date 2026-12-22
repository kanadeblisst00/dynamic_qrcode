package main

import (
	"bytes"
	"crypto/tls"
	"fmt"
	"io"
	"log"
	"mime"
	"net"
	"net/http"
	"net/smtp"
	"net/url"
	"os"
	"strings"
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

var notifySem = make(chan struct{}, 16)

func notifyAsync(title string) {
	notifyMessageAsync("码枢 · 达到阈值", "limit", title, title+" 已达阈值，请检查分配规则。")
}

func notifySyncAlertAsync(subject, title, msg string) {
	notifyMessageAsync(subject, "sync_worker", title, msg)
}

func notifyMessageAsync(subject, event, title, msg string) {
	select {
	case notifySem <- struct{}{}:
		go func() {
			defer func() {
				if r := recover(); r != nil {
					log.Printf("notification panic: %v", r)
				}
				<-notifySem
			}()
			notifyMessage(subject, event, title, msg)
		}()
	default:
		log.Printf("notification queue full, skipped: %s", title)
	}
}

func notify(title string) {
	notifyMessage("码枢 · 达到阈值", "limit", title, title+" 已达阈值，请检查分配规则。")
}

func notifyMessage(subject, event, title, msg string) {
	if dest := os.Getenv("NOTIFY_EMAIL"); dest != "" {
		if sendMail(dest, subject, msg) != nil {
			log.Printf("%s email failed", event)
		}
	}
	if dest := os.Getenv("NOTIFY_WEBHOOK"); dest != "" {
		var resp *http.Response
		var e error
		switch os.Getenv("NOTIFY_FORMAT") {
		case "serverchan":
			resp, e = client.PostForm(dest, url.Values{"title": {subject}, "desp": {msg}})
		default:
			payload := object{"event": event, "title": title, "message": msg}
			switch os.Getenv("NOTIFY_FORMAT") {
			case "wecom":
				payload = object{"msgtype": "text", "text": object{"content": msg}}
			case "bark":
				payload = object{"title": subject, "body": msg}
			}
			resp, e = client.Post(dest, "application/json", bytes.NewBufferString(encode(payload)))
		}
		if e != nil {
			log.Printf("%s notification failed", event)
			return
		}
		defer resp.Body.Close()
		_, _ = io.Copy(io.Discard, io.LimitReader(resp.Body, 4096))
		if resp.StatusCode/100 != 2 {
			log.Printf("%s notification rejected", event)
		}
	}
}
