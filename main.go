package main

import (
	"bytes"
	"context"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"
	"github.com/jackc/pgx/v5/stdlib"
	"github.com/skip2/go-qrcode"
	"golang.org/x/crypto/bcrypt"
	_ "time/tzdata"
)

//go:embed web/* schema.sql
var files embed.FS

type app struct {
	db       *sql.DB
	base     string
	now      func() time.Time
	mail     func(string, string, string) error
	wx       wechat
	mini     miniAccess
	mu       sync.Mutex
	attempts map[string]int
	resetAt  int64
}
type object map[string]any
type problem struct {
	status  int
	message string
}

func fail(status int, msg string) { panic(problem{status, msg}) }
func require(ok bool, msg string) {
	if !ok {
		fail(400, msg)
	}
}
func check(err error) {
	if err != nil {
		var dbErr *pgconn.PgError
		if errors.As(err, &dbErr) {
			switch dbErr.Code {
			case "23505":
				fail(409, "记录已存在，请检查名称、邮箱或卡密")
			case "23503", "40001", "40P01":
				fail(409, "关联数据已变动，请刷新后重试")
			case "22021", "22P02", "22003", "23514":
				fail(400, "提交的数据格式或取值无效")
			}
			log.Printf("PostgreSQL SQLSTATE=%s", dbErr.Code)
		}
		panic(err)
	}
}
func token(n int) string {
	b := make([]byte, n)
	_, err := rand.Read(b)
	check(err)
	return hex.EncodeToString(b)
}
func digest(s string) string { return fmt.Sprintf("%x", sha256.Sum256([]byte(s))) }
func encode(v any) string    { b, e := json.Marshal(v); check(e); return string(b) }
func decode[T any](r *http.Request, v *T) {
	d := json.NewDecoder(r.Body)
	d.DisallowUnknownFields()
	require(d.Decode(&v) == nil && v != nil && d.Decode(new(any)) == io.EOF, "请检查提交的字段与数据格式")
}
func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}
func ipOf(r *http.Request) string {
	h, _, _ := net.SplitHostPort(r.RemoteAddr)
	if proxy := os.Getenv("TRUSTED_PROXY"); proxy != "" && h == proxy {
		if ip := net.ParseIP(r.Header.Get("X-Real-IP")); ip != nil {
			return ip.String()
		}
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.String()
	}
	return h
}
func isLocalURL(u *url.URL) bool {
	return u != nil && (strings.EqualFold(u.Hostname(), "localhost") || net.ParseIP(u.Hostname()).IsLoopback())
}
func origin(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != "" && u.User == nil && u.Path == "" && u.RawQuery == "" && u.Fragment == "" && !strings.ContainsAny(raw, "\\?#")
}
func env(k, fallback string) string {
	if s := os.Getenv(k); s != "" {
		return s
	}
	return fallback
}

func openApp(databaseURL, base string) (*app, error) {
	base = strings.TrimRight(base, "/")
	if !origin(base) {
		return nil, errors.New("PUBLIC_URL 需要完整的 http(s) 地址，不含路径")
	}
	if !strings.HasPrefix(databaseURL, "postgres://") && !strings.HasPrefix(databaseURL, "postgresql://") {
		return nil, errors.New("请设置 PostgreSQL 连接地址 DATABASE_URL")
	}
	cfg, err := pgx.ParseConfig(databaseURL)
	if err != nil {
		return nil, errors.New("DATABASE_URL 格式错误")
	}
	db := stdlib.OpenDB(*cfg)
	db.SetMaxOpenConns(16)
	db.SetMaxIdleConns(4)
	db.SetConnMaxIdleTime(5 * time.Minute)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	if err := initialize(ctx, db); err != nil {
		db.Close()
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) {
			return nil, fmt.Errorf("PostgreSQL 初始化失败 (SQLSTATE %s)", pgErr.Code)
		}
		return nil, errors.New("PostgreSQL 连接失败，请检查数据库地址、认证和网络")
	}
	loc, _ := time.LoadLocation("Asia/Shanghai")
	return &app{db: db, base: base, now: func() time.Time { return time.Now().In(loc) }, mail: sendMail}, nil
}

// Serialize first-time schema creation across instances without locking normal requests.
func initialize(ctx context.Context, db *sql.DB) error {
	tx, err := db.BeginTx(ctx, nil)
	if err != nil {
		return err
	}
	defer tx.Rollback()
	if _, err = tx.ExecContext(ctx, "SELECT pg_advisory_xact_lock(hashtext(current_schema()),hashtext('ylb.schema'))"); err != nil {
		return err
	}
	schema, err := files.ReadFile("schema.sql")
	if err != nil {
		return err
	}
	if _, err = tx.ExecContext(ctx, string(schema)); err != nil {
		return err
	}
	return tx.Commit()
}
func main() {
	addr := env("ADDR", "127.0.0.1:8080")
	a, err := openApp(os.Getenv("DATABASE_URL"), env("PUBLIC_URL", "http://"+addr))
	if err != nil {
		log.Fatal(err)
	}
	defer a.db.Close()
	server := http.Server{Addr: addr, Handler: a.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 90 * time.Second}
	log.Printf("引流宝 %s", a.base)
	if err := server.ListenAndServe(); err != nil && err != http.ErrServerClosed {
		log.Fatal(err)
	}
}

type request struct {
	*app
	w           http.ResponseWriter
	r           *http.Request
	tx          *sql.Tx
	user        User
	settings    Settings
	nowTime     time.Time
	apiKey      bool
	keyHash     string
	scopes      []string
	auditTarget string
	auditAction string
}

func (q *request) unix() int64 { return q.nowTime.Unix() }
func (q *request) exec(stmt string, args ...any) sql.Result {
	res, e := q.tx.ExecContext(q.r.Context(), stmt, args...)
	check(e)
	return res
}
func (q *request) row(stmt string, args ...any) *sql.Row {
	return q.tx.QueryRowContext(q.r.Context(), stmt, args...)
}
func (q *request) rows(stmt string, args ...any) *sql.Rows {
	rs, e := q.tx.QueryContext(q.r.Context(), stmt, args...)
	check(e)
	return rs
}
func found(e error) bool {
	if errors.Is(e, sql.ErrNoRows) {
		return false
	}
	check(e)
	return true
}
func (q *request) begin() {
	var e error
	var opts *sql.TxOptions
	// Keep project data, statistics and stock in one snapshot across console reads.
	// Bearer requests also write quota counters and need read-committed locking.
	if q.r.Method == "GET" && strings.HasPrefix(q.r.URL.Path, "/api/") && q.r.Header.Get("Authorization") == "" {
		opts = &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}
	}
	q.tx, e = q.db.BeginTx(q.r.Context(), opts)
	check(e)
	var raw string
	stmt := "SELECT data FROM settings WHERE id=1"
	// Configuration changes and the first administrator are serialized. Project
	// edits retain their domain authorization until the transaction finishes.
	switch {
	case strings.HasPrefix(q.r.URL.Path, "/api/manage/") || q.r.URL.Path == "/api/auth/setup":
		stmt += " FOR UPDATE"
	case q.r.Method != "GET" && (strings.HasPrefix(q.r.URL.Path, "/api/projects") || q.r.URL.Path == "/api/batch"):
		stmt += " FOR SHARE"
	}
	check(q.row(stmt).Scan(&raw))
	check(json.Unmarshal([]byte(raw), &q.settings))
}
func (q *request) commit() {
	if q.apiKey || q.r.URL.Path == "/api/keys" && q.r.Method != "GET" {
		id := "console"
		if q.apiKey {
			id = q.keyHash[:16]
		}
		target := q.auditTarget
		if target == "" {
			target = q.r.PathValue("slug") + q.r.PathValue("id")
		}
		op := strings.Replace(q.r.Pattern, "{op}", q.r.PathValue("op"), 1)
		if q.r.Pattern == "GET /api/projects/{slug}" && q.r.URL.Query().Get("view") == "stock" {
			op += "?view=stock"
		}
		if q.r.Pattern == "POST /api/keys" && q.auditAction != "" {
			op += " " + q.auditAction
		}
		q.exec("INSERT INTO api_audit(owner,key_id,at,ip,operation,target) VALUES($1,$2,$3,$4,$5,$6)", q.user.ID, id, q.unix(), ipOf(q.r), op, target)
	}
	check(q.tx.Commit())
	q.tx = nil
}
func (q *request) close() {
	if q.tx != nil {
		_ = q.tx.Rollback()
	}
}
func (q *request) send(data any) { q.commit(); reply(q.w, data) }
func (a *app) routes() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /web/", http.FileServerFS(files))
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		http.ServeFileFS(w, r, files, "web/mark.svg")
	})
	for _, path := range []string{"/{$}", "/console/", "/install/"} {
		mux.HandleFunc("GET "+path, func(w http.ResponseWriter, r *http.Request) {
			b, _ := files.ReadFile("web/index.html")
			w.Header().Set("Content-Type", "text/html; charset=utf-8")
			_, _ = w.Write(b)
		})
	}
	handle := func(route string, fn func(*request)) {
		mux.HandleFunc(route, func(w http.ResponseWriter, r *http.Request) {
			q := &request{app: a, w: w, r: r, nowTime: a.now()}
			defer q.close()
			if r.Method == "HEAD" {
				w.WriteHeader(405)
				return
			}
			if r.Method != "GET" && r.Header.Get("X-YLB") != "1" && r.Header.Get("Authorization") == "" {
				fail(403, "请求缺少来源标识")
			}
			max := int64(2 << 20)
			if r.URL.Path == "/api/assets" {
				max = 32 << 20
			}
			r.Body = http.MaxBytesReader(w, r.Body, max)
			// Finish reading bounded inputs before opening the database transaction.
			if r.Method != "GET" && r.Body != nil {
				b, err := io.ReadAll(r.Body)
				if err != nil {
					fail(413, "请求内容过大或不完整")
				}
				r.Body = io.NopCloser(bytes.NewReader(b))
			}
			q.begin()
			fn(q)
		})
	}
	handle("GET /api/state", (*request).state)
	handle("POST /api/auth/{op}", (*request).auth)
	handle("POST /api/manage/{op}", (*request).manage)
	handle("GET /api/manage", (*request).adminData)
	handle("POST /api/keys", (*request).keys)
	handle("PUT /api/keys", (*request).keys)
	handle("GET /api/keys", (*request).listKeys)
	handle("GET /api/audit", (*request).audit)
	handle("GET /api/account", (*request).account)
	handle("GET /api/settings", (*request).getSettings)
	handle("GET /api/projects", (*request).list)
	handle("POST /api/projects", (*request).save)
	handle("POST /api/batch", (*request).batch)
	handle("GET /api/projects/{slug}", (*request).details)
	handle("PUT /api/projects/{slug}", (*request).save)
	handle("DELETE /api/projects/{slug}", (*request).remove)
	handle("POST /api/projects/{slug}/{op}", (*request).action)
	handle("GET /api/stats", (*request).stats)
	handle("GET /api/assets", (*request).assets)
	handle("POST /api/assets", (*request).upload)
	handle("DELETE /api/assets/{id}", (*request).deleteAsset)
	handle("GET /media/{id}", (*request).media)
	handle("GET /qr/{slug}", (*request).qr)
	handle("GET /s/{slug}", (*request).visit)
	handle("GET /{slug}", (*request).visit)
	handle("GET /s/{$}", (*request).visit)
	handle("POST /event/{receipt}", (*request).event)
	handle("POST /claim/{slug}", (*request).claim)
	handle("POST /api/external/scheme", (*request).miniScheme)
	handle("POST /api/mini/{slug}", (*request).miniClaim)
	handle("GET /api/wx/{slug}", (*request).signature)
	protected := http.NewCrossOriginProtection().Handler(mux)
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' https: http: data:; script-src 'self' https://res.wx.qq.com; frame-src https: http:; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		defer func() {
			if x := recover(); x != nil {
				if err, ok := x.(error); ok && r.Context().Err() != nil && errors.Is(err, context.Canceled) {
					return
				}
				p, ok := x.(problem)
				if !ok {
					log.Printf("request failure %s: %T", r.Pattern, x)
					p = problem{500, "服务处理失败，请查看运行日志"}
				}
				if strings.HasPrefix(r.URL.Path, "/api/") || r.Method != "GET" {
					h.Set("Content-Type", "application/json; charset=utf-8")
					w.WriteHeader(p.status)
					reply(w, object{"error": p.message})
				} else {
					renderError(w, p)
				}
			}
		}()
		protected.ServeHTTP(w, r)
	})
}
func (q *request) qr() {
	p := q.load(q.r.PathValue("slug"))
	img, e := qrcode.Encode(p.URL, qrcode.Medium, 640)
	check(e)
	q.commit()
	q.w.Header().Set("Content-Type", "image/png")
	_, _ = q.w.Write(img)
}
func password(s string) string {
	require(len(s) >= 10 && len(s) <= 72, "密码长度须为 10 至 72 字节")
	b, e := bcrypt.GenerateFromPassword([]byte(s), bcrypt.DefaultCost)
	check(e)
	return string(b)
}
