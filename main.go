package main

import (
	"bytes"
	"compress/gzip"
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
	"os/signal"
	"strings"
	"sync"
	"syscall"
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

type attemptEntry struct {
	count   int
	resetAt int64
}

type app struct {
	db       *sql.DB
	base     string
	now      func() time.Time
	mail     func(string, string, string) error
	geo      *geoDB
	mu       sync.Mutex
	attempts map[string]attemptEntry
}
type object map[string]any
type problem struct {
	status  int
	message string
	code    string
}

func fail(status int, msg string) { panic(problem{status: status, message: msg}) }
func failCode(status int, code, msg string) {
	panic(problem{status: status, message: msg, code: code})
}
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
				fail(409, "记录已存在，请检查名称或邮箱")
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
func trustedProxy(r *http.Request) bool {
	if r == nil {
		return false
	}
	proxy := os.Getenv("TRUSTED_PROXY")
	if proxy == "" {
		return false
	}
	h, _, _ := net.SplitHostPort(r.RemoteAddr)
	return h == proxy
}
func ipOf(r *http.Request) string {
	h, _, _ := net.SplitHostPort(r.RemoteAddr)
	if trustedProxy(r) {
		if ip := net.ParseIP(r.Header.Get("X-Real-IP")); ip != nil {
			return ip.String()
		}
	}
	if ip := net.ParseIP(h); ip != nil {
		return ip.String()
	}
	return h
}
func parseIDs(raw []int, max int, msg string) []int64 {
	seen := make(map[int]bool, len(raw))
	ids := make([]int64, 0, len(raw))
	for _, id := range raw {
		require(id > 0, "编号无效")
		if !seen[id] {
			seen[id] = true
			ids = append(ids, int64(id))
		}
	}
	require(len(ids) > 0 && len(ids) <= max, msg)
	return ids
}
func parseUniqueStrings(raw []string, max int, emptyMsg, countMsg string) []string {
	seen := make(map[string]bool, len(raw))
	out := make([]string, 0, len(raw))
	for _, s := range raw {
		s = strings.TrimSpace(s)
		require(s != "", emptyMsg)
		if !seen[s] {
			seen[s] = true
			out = append(out, s)
		}
	}
	require(len(out) > 0 && len(out) <= max, countMsg)
	return out
}
func activeProjectSQL(alias, param string) string {
	return fmt.Sprintf("NOT COALESCE((%sdata->>'Disabled')::boolean,false) AND (COALESCE((%sdata->>'Expires')::bigint,0)=0 OR (%sdata->>'Expires')::bigint>%s)", alias, alias, alias, param)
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
	return &app{db: db, base: base, now: func() time.Time { return time.Now().In(loc) }, mail: sendMail, geo: loadGeoDB()}, nil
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

type mcpAuditKey struct{}

func main() {
	if len(os.Args) > 1 && os.Args[1] == "mcp" {
		runMCPCommand(os.Args[2:])
		return
	}
	addr := env("ADDR", "127.0.0.1:8080")
	a, err := openApp(os.Getenv("DATABASE_URL"), env("PUBLIC_URL", "http://"+addr))
	if err != nil {
		log.Fatal(err)
	}
	defer a.db.Close()
	server := http.Server{Addr: addr, Handler: a.routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 45 * time.Second, IdleTimeout: 90 * time.Second}
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	go a.startCleanupLoop(ctx)
	go func() {
		<-ctx.Done()
		shutCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
		defer cancel()
		_ = server.Shutdown(shutCtx)
	}()
	log.Printf("码枢 %s", a.base)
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
	skipAudit   bool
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
	publicBinary := q.r.Method == "GET" && (strings.HasPrefix(q.r.URL.Path, "/media/") || strings.HasPrefix(q.r.URL.Path, "/qr/"))
	// Keep project data, statistics and stock in one snapshot across console reads.
	// Bearer requests also write quota counters and need read-committed locking.
	if publicBinary || q.r.Method == "GET" && strings.HasPrefix(q.r.URL.Path, "/api/") && q.r.Header.Get("Authorization") == "" {
		opts = &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true}
	}
	q.tx, e = q.db.BeginTx(q.r.Context(), opts)
	check(e)
	if publicBinary {
		return
	}
	var raw string
	stmt := "SELECT data FROM settings WHERE id=1"
	// Configuration changes and the first administrator are serialized. Project
	// edits retain their domain authorization until the transaction finishes.
	switch {
	case q.r.Method != "GET" && (strings.HasPrefix(q.r.URL.Path, "/api/manage/") || q.r.URL.Path == "/api/auth/setup"):
		stmt += " FOR UPDATE"
	case q.r.Method != "GET" && (strings.HasPrefix(q.r.URL.Path, "/api/projects") || strings.HasPrefix(q.r.URL.Path, "/api/assets") || q.r.URL.Path == "/api/batch" || q.r.URL.Path == "/api/auth/register"):
		stmt += " FOR SHARE"
	}
	check(q.row(stmt).Scan(&raw))
	check(json.Unmarshal([]byte(raw), &q.settings))
}
func (q *request) commit() {
	if !q.skipAudit && (q.apiKey || q.r.URL.Path == "/api/keys" && q.r.Method != "GET") {
		id := "console"
		if q.apiKey {
			id = q.keyHash[:16]
		}
		target := q.auditTarget
		if target == "" {
			target = q.r.PathValue("slug") + q.r.PathValue("id")
		}
		op := strings.Replace(q.r.Pattern, "{op}", q.r.PathValue("op"), 1)
		if q.r.Pattern == "POST /api/keys" && q.auditAction != "" {
			op += " " + q.auditAction
		}
		if mcpOp, ok := q.r.Context().Value(mcpAuditKey{}).(string); ok && mcpOp != "" {
			op = "MCP " + mcpOp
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
	webFS := http.FileServerFS(files)
	mux.HandleFunc("GET /web/", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=300")
		webFS.ServeHTTP(w, r)
	})
	mux.HandleFunc("GET /healthz", a.healthz)
	mux.HandleFunc("GET /api/qr-preview/{style}", func(w http.ResponseWriter, r *http.Request) {
		pngBytes, ok := qrStylePreviewPNG(r.PathValue("style"))
		if !ok {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "image/png")
		w.Header().Set("Cache-Control", "public, max-age=86400")
		_, _ = w.Write(pngBytes)
	})
	mux.HandleFunc("GET /favicon.ico", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=300")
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
			} else if strings.HasSuffix(r.URL.Path, "/targets/sync") {
				max = 8 << 20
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
	handle("GET /api/manage/user/{id}", (*request).inspectUser)
	handle("POST /api/manage/users/batch-delete", (*request).batchDeleteUsers)
	handle("POST /api/manage/projects/batch-delete", (*request).adminBatchDeleteProjects)
	handle("POST /api/keys", (*request).keys)
	handle("PUT /api/keys", (*request).keys)
	handle("GET /api/keys", (*request).listKeys)
	handle("GET /api/audit", (*request).audit)
	handle("GET /api/account", (*request).account)
	handle("GET /api/settings", (*request).getSettings)
	handle("GET /api/projects", (*request).list)
	handle("POST /api/projects", (*request).save)
	handle("POST /api/projects/batch-delete", (*request).batchDeleteProjects)
	handle("POST /api/batch", (*request).batch)
	handle("GET /api/projects/{slug}", (*request).details)
	handle("PUT /api/projects/{slug}", (*request).save)
	handle("DELETE /api/projects/{slug}", (*request).remove)
	handle("POST /api/projects/{slug}/targets/sync", (*request).syncTarget)
	handle("POST /api/projects/{slug}/sync/auto-create/claim", (*request).syncAutoCreateClaim)
	handle("POST /api/projects/{slug}/sync/auto-create/release", (*request).syncAutoCreateRelease)
	handle("POST /api/projects/{slug}/{op}", (*request).action)
	handle("POST /api/sync/poll", (*request).syncPoll)
	handle("POST /api/sync/yield", (*request).syncYield)
	handle("GET /api/sync/status", (*request).syncStatus)
	handle("DELETE /api/sync/workers/{id}", (*request).deleteSyncWorker)
	handle("GET /api/stats", (*request).stats)
	handle("GET /api/visits", (*request).visits)
	handle("GET /api/assets", (*request).assets)
	handle("POST /api/assets", (*request).upload)
	handle("POST /api/assets/batch-delete", (*request).batchDeleteAssets)
	handle("DELETE /api/assets/{id}", (*request).deleteAsset)
	handle("GET /media/{id}", (*request).media)
	handle("GET /qr/{slug}", (*request).qr)
	handle("GET /s/{slug}", (*request).visit)
	handle("GET /{slug}", (*request).visit)
	handle("GET /s/{$}", (*request).visit)
	handle("POST /event/{receipt}", (*request).event)
	internal := a.wrapRecovery(mux)
	mcpHandler := a.mcpHTTPHandler(internal)
	mux.HandleFunc("GET /mcp", mcpHandler)
	mux.HandleFunc("POST /mcp", mcpHandler)
	mux.HandleFunc("DELETE /mcp", mcpHandler)
	cop := http.NewCrossOriginProtection()
	cop.AddInsecureBypassPattern("/mcp")
	return a.wrapRecovery(compressHandler(cop.Handler(mux)))
}

func (a *app) startCleanupLoop(ctx context.Context) {
	cleanupTicker := time.NewTicker(15 * time.Minute)
	syncTicker := time.NewTicker(time.Minute)
	defer cleanupTicker.Stop()
	defer syncTicker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-syncTicker.C:
			if a == nil || a.db == nil {
				continue
			}
			cctx, cancel := context.WithTimeout(ctx, 15*time.Second)
			a.runSyncMaintenance(cctx)
			cancel()
		case <-cleanupTicker.C:
			if a == nil || a.db == nil {
				continue
			}
			nowUnix := a.now().Unix()
			cctx, cancel := context.WithTimeout(ctx, 10*time.Second)
			if _, err := a.db.ExecContext(cctx, "DELETE FROM tokens WHERE expires>0 AND expires<=$1", nowUnix); err != nil {
				log.Printf("cleanup tokens failed: %v", err)
			}
			if _, err := a.db.ExecContext(cctx, "DELETE FROM sticky WHERE expires<=$1", nowUnix); err != nil {
				log.Printf("cleanup sticky failed: %v", err)
			}
			cancel()
		}
	}
}

func (a *app) healthz(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	if a != nil && a.db != nil {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()
		if err := a.db.PingContext(ctx); err != nil {
			w.WriteHeader(http.StatusServiceUnavailable)
			_ = json.NewEncoder(w).Encode(object{"status": "unavailable"})
			return
		}
	}
	w.WriteHeader(http.StatusOK)
	_ = json.NewEncoder(w).Encode(object{"status": "ok"})
}

var gzipPool = sync.Pool{
	New: func() any {
		return gzip.NewWriter(io.Discard)
	},
}

type gzipResponseWriter struct {
	http.ResponseWriter
	gz          *gzip.Writer
	decided     bool
	shouldGzip  bool
	wroteHeader bool
}

func compressibleContentType(ct string) bool {
	ct = strings.ToLower(ct)
	return strings.HasPrefix(ct, "text/") ||
		strings.Contains(ct, "application/json") ||
		strings.Contains(ct, "application/javascript") ||
		strings.Contains(ct, "image/svg+xml")
}

func (w *gzipResponseWriter) decide(status int) {
	if w.decided {
		return
	}
	w.decided = true
	if status == http.StatusNoContent || status == http.StatusNotModified || w.Header().Get("Content-Encoding") != "" {
		return
	}
	if compressibleContentType(w.Header().Get("Content-Type")) {
		w.shouldGzip = true
		w.Header().Set("Content-Encoding", "gzip")
		w.Header().Add("Vary", "Accept-Encoding")
		w.Header().Del("Content-Length")
		gz := gzipPool.Get().(*gzip.Writer)
		gz.Reset(w.ResponseWriter)
		w.gz = gz
	}
}

func (w *gzipResponseWriter) WriteHeader(status int) {
	if w.wroteHeader {
		return
	}
	w.wroteHeader = true
	w.decide(status)
	w.ResponseWriter.WriteHeader(status)
}

func (w *gzipResponseWriter) Write(b []byte) (int, error) {
	if !w.wroteHeader {
		if w.Header().Get("Content-Type") == "" {
			w.Header().Set("Content-Type", http.DetectContentType(b))
		}
		w.WriteHeader(http.StatusOK)
	}
	if w.shouldGzip && w.gz != nil {
		return w.gz.Write(b)
	}
	return w.ResponseWriter.Write(b)
}

func (w *gzipResponseWriter) Flush() {
	if w.gz != nil {
		_ = w.gz.Flush()
	}
	if f, ok := w.ResponseWriter.(http.Flusher); ok {
		f.Flush()
	}
}

func compressHandler(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !strings.Contains(r.Header.Get("Accept-Encoding"), "gzip") || r.Method == http.MethodHead {
			next.ServeHTTP(w, r)
			return
		}
		grw := &gzipResponseWriter{ResponseWriter: w}
		defer func() {
			if grw.gz != nil {
				_ = grw.gz.Close()
				grw.gz.Reset(io.Discard)
				gzipPool.Put(grw.gz)
			}
		}()
		next.ServeHTTP(grw, r)
	})
}
func (a *app) wrapRecovery(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Cache-Control", "no-store")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		h.Set("Content-Security-Policy", "default-src 'self'; style-src 'self' 'unsafe-inline'; img-src 'self' https: http: data:; script-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
		defer func() {
			if x := recover(); x != nil {
				if err, ok := x.(error); ok && r.Context().Err() != nil && errors.Is(err, context.Canceled) {
					return
				}
				p, ok := x.(problem)
				if !ok {
					log.Printf("request failure %s %s: %v", r.Method, r.Pattern, x)
					p = problem{status: 500, message: "服务处理失败，请查看运行日志"}
				}
				if strings.HasPrefix(r.URL.Path, "/api/") || r.URL.Path == "/mcp" || r.Method != "GET" {
					h.Set("Content-Type", "application/json; charset=utf-8")
					w.WriteHeader(p.status)
					errBody := object{"error": p.message}
					if p.code != "" {
						errBody["code"] = p.code
					}
					_ = json.NewEncoder(w).Encode(errBody)
				} else {
					renderError(w, p)
				}
			}
		}()
		next.ServeHTTP(w, r)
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
