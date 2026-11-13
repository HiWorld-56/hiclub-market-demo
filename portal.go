package main

import (
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hmac"
	"crypto/pbkdf2"
	"crypto/rand"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"errors"
	"log"
	"net/http"
	"net/url"
	"os"
	"os/signal"
	"path/filepath"
	"regexp"
	"strings"
	"sync"
	"syscall"
	"time"

	hi "github.com/HiWorld-56/hi-proto/go/hi"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
)

type PortalConfig struct {
	Listen    string `json:"listen"`
	PublicURL string `json:"publicUrl"`
	MarketURL string `json:"marketUrl"`
	DataDir   string `json:"dataDir"`
	CAFile    string `json:"caFile"`
	MasterKey string `json:"masterKey"`
}
type Merchant struct {
	ID      string `json:"id"`
	Owner   string `json:"-"`
	Name    string `json:"name"`
	Logo    string `json:"logo"`
	Slug    string `json:"slug"`
	Enabled bool   `json:"enabled"`
}
type PortalAccount struct{ ID, Name, Scope string }
type runtimeSlot struct {
	app    *App
	active int
	used   time.Time
}
type Portal struct {
	cfg       PortalConfig
	base      Config
	db        *sql.DB
	market    Market
	key       []byte
	mu        sync.Mutex
	runtimes  map[string]*runtimeSlot
	hashSlots chan struct{}
}

func sealSecret(c cipher.AEAD, b, aad []byte) ([]byte, error) {
	nonce := make([]byte, c.NonceSize())
	if _, e := rand.Read(nonce); e != nil {
		return nil, e
	}
	return c.Seal(nonce, nonce, b, aad), nil
}
func openSecret(c cipher.AEAD, b, aad []byte) ([]byte, error) {
	if len(b) < c.NonceSize() {
		return nil, errors.New("加密连接记录损坏")
	}
	return c.Open(nil, b[:c.NonceSize()], b[c.NonceSize():], aad)
}
func (p *Portal) derive(label string) []byte {
	m := hmac.New(sha256.New, p.key)
	m.Write([]byte(label))
	return m.Sum(nil)
}
func (p *Portal) open() error {
	if len(p.key) != 32 {
		return errors.New("portal masterKey需要32字节")
	}
	if e := os.MkdirAll(p.cfg.DataDir, 0700); e != nil {
		return e
	}
	db, e := sql.Open("sqlite3", filepath.Join(p.cfg.DataDir, "portal.db")+"?_journal_mode=WAL&_busy_timeout=10000&_foreign_keys=on")
	if e != nil {
		return e
	}
	db.SetMaxOpenConns(1)
	p.db = db
	schema := []string{
		"CREATE TABLE IF NOT EXISTS accounts(id TEXT PRIMARY KEY,scope TEXT NOT NULL,login TEXT NOT NULL,name TEXT NOT NULL,salt BLOB NOT NULL,hash BLOB NOT NULL,created_at INTEGER NOT NULL,UNIQUE(scope,login))",
		"CREATE TABLE IF NOT EXISTS merchants(id TEXT PRIMARY KEY,owner TEXT NOT NULL UNIQUE REFERENCES accounts(id),name TEXT NOT NULL,logo TEXT NOT NULL,slug TEXT NOT NULL UNIQUE,enabled INTEGER NOT NULL DEFAULT 0)",
		"CREATE TABLE IF NOT EXISTS portal_sessions(id TEXT PRIMARY KEY,account TEXT NOT NULL REFERENCES accounts(id),scope TEXT NOT NULL,expires INTEGER NOT NULL)",
		"CREATE INDEX IF NOT EXISTS portal_session_expiry ON portal_sessions(expires)",
		"CREATE TABLE IF NOT EXISTS auth_attempts(bucket TEXT PRIMARY KEY,window INTEGER NOT NULL,attempts INTEGER NOT NULL)",
		"CREATE TABLE IF NOT EXISTS deliveries(token TEXT PRIMARY KEY,merchant TEXT NOT NULL,order_id TEXT NOT NULL UNIQUE,buyer TEXT NOT NULL,content BLOB NOT NULL)",
	}
	for _, s := range schema {
		if _, e = db.Exec(s); e != nil {
			db.Close()
			return e
		}
	}
	if e = os.Chmod(filepath.Join(p.cfg.DataDir, "portal.db"), 0600); e != nil {
		db.Close()
		return e
	}
	p.runtimes = map[string]*runtimeSlot{}
	p.hashSlots = make(chan struct{}, 4)
	return nil
}
func runPortal(path string) error {
	b, e := os.ReadFile(path)
	if e != nil {
		return e
	}
	var c PortalConfig
	if e = json.Unmarshal(b, &c); e != nil {
		return e
	}
	if c.Listen == "" || c.DataDir == "" {
		return errors.New("portal缺少监听或数据目录")
	}
	base := Config{MarketURL: c.MarketURL, CAFile: c.CAFile}
	switch c.PublicURL {
	case "https://product-supplier.hi.lan/commerce":
		base.PublicURL = "https://product-supplier.hi.lan/demo"
	case "https://market-demo.mados.net/commerce":
		base.PublicURL = "https://market-demo.mados.net/demo"
	default:
		return errors.New("portal入口环境无效")
	}
	if e = base.validateEnvironment(); e != nil {
		return e
	}
	if e = checkHost(base); e != nil {
		return e
	}
	key, e := base64.StdEncoding.DecodeString(c.MasterKey)
	if e != nil {
		return errors.New("portal masterKey编码无效")
	}
	m, e := newMarket(base)
	if e != nil {
		return e
	}
	p := &Portal{cfg: c, base: base, key: key, market: m}
	if e = p.open(); e != nil {
		return e
	}
	defer p.close()
	srv := &http.Server{Addr: c.Listen, Handler: p, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 20 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second, MaxHeaderBytes: 16384}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()
	log.Printf("commerce %s listening %s (%s)", version, c.Listen, base.Environment)
	e = srv.ListenAndServe()
	if errors.Is(e, http.ErrServerClosed) {
		return nil
	}
	return e
}
func (p *Portal) close() {
	p.mu.Lock()
	defer p.mu.Unlock()
	for _, s := range p.runtimes {
		s.app.store.db.Close()
	}
	p.db.Close()
}
func (p *Portal) merchant(where, value string) (Merchant, error) {
	if where != "owner" && where != "slug" && where != "id" {
		return Merchant{}, errors.New("无效定位")
	}
	var m Merchant
	e := p.db.QueryRow("SELECT id,owner,name,logo,slug,enabled FROM merchants WHERE "+where+"=?", value).Scan(&m.ID, &m.Owner, &m.Name, &m.Logo, &m.Slug, &m.Enabled)
	if e != nil {
		return m, errors.New("店铺不存在")
	}
	return m, nil
}
func (p *Portal) runtime(m Merchant) (*App, func(), error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	slot := p.runtimes[m.ID]
	if slot == nil {
		if len(p.runtimes) >= 64 {
			var oldest string
			var at time.Time
			for id, s := range p.runtimes {
				if s.active == 0 && (oldest == "" || s.used.Before(at)) {
					oldest = id
					at = s.used
				}
			}
			if oldest == "" {
				return nil, nil, errors.New("服务繁忙，请稍后重试")
			}
			p.runtimes[oldest].app.store.db.Close()
			delete(p.runtimes, oldest)
		}
		s, e := openStore(filepath.Join(p.cfg.DataDir, "merchants", m.ID, "business.db"))
		if e != nil {
			return nil, nil, e
		}
		block, e := aes.NewCipher(p.derive("connection:" + m.ID))
		if e != nil {
			s.db.Close()
			return nil, nil, e
		}
		s.cipher, e = cipher.NewGCM(block)
		if e != nil {
			s.db.Close()
			return nil, nil, e
		}
		c := p.base
		c.PublicURL = p.cfg.PublicURL + "/provider/" + m.ID
		c.Retail = Operator{}
		c.Suppliers = map[string]Operator{"supply": {CallbackToken: base64.RawURLEncoding.EncodeToString(p.derive("callback:" + m.ID))}}
		a := &App{cfg: c, store: s, market: p.market, deliveries: p, merchantID: m.ID}
		if e = a.loadConnections(); e != nil {
			s.db.Close()
			return nil, nil, e
		}
		slot = &runtimeSlot{app: a}
		p.runtimes[m.ID] = slot
	}
	slot.active++
	slot.used = time.Now()
	return slot.app, func() { p.mu.Lock(); defer p.mu.Unlock(); slot.active--; slot.used = time.Now() }, nil
}

var portalLoginPattern = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9_.@+-]{2,79}$`)

func (p *Portal) password(password string, salt []byte) ([]byte, error) {
	select {
	case p.hashSlots <- struct{}{}:
	default:
		return nil, errors.New("服务繁忙，请稍后重试")
	}
	defer func() { <-p.hashSlots }()
	return pbkdf2.Key(sha256.New, password, salt, 600000, 32)
}
func (p *Portal) authBudget(scope, login string) error {
	bucket := fingerprint([]byte(scope + ":" + strings.ToLower(login)))
	window := time.Now().Unix() / 900
	_, e := p.db.Exec("INSERT INTO auth_attempts(bucket,window,attempts) VALUES(?,?,1) ON CONFLICT(bucket) DO UPDATE SET attempts=CASE WHEN window=excluded.window THEN attempts+1 ELSE 1 END,window=excluded.window", bucket, window)
	if e != nil {
		return e
	}
	var count int
	if e = p.db.QueryRow("SELECT attempts FROM auth_attempts WHERE bucket=?", bucket).Scan(&count); e != nil {
		return e
	}
	if count > 15 {
		return errors.New("尝试过于频繁，请15分钟后重试")
	}
	_, e = p.db.Exec("DELETE FROM auth_attempts WHERE window<?", window-1)
	return e
}
func (p *Portal) account(w http.ResponseWriter, r *http.Request, scope, path, action string) error {
	var in struct {
		Login    string `json:"login"`
		Password string `json:"password"`
		Name     string `json:"name"`
	}
	if e := body(r, &in); e != nil {
		return e
	}
	in.Login = strings.ToLower(strings.TrimSpace(in.Login))
	in.Name = strings.TrimSpace(in.Name)
	if !portalLoginPattern.MatchString(in.Login) || len(in.Password) < 12 || len(in.Password) > 128 {
		return errors.New("账号需3–80位，密码需12–128位")
	}
	if e := p.authBudget(scope, in.Login); e != nil {
		return e
	}
	id := ""
	if action == "register" {
		if in.Name == "" || len([]rune(in.Name)) > 80 {
			return errors.New("请填写不超过80字的名称")
		}
		salt := make([]byte, 24)
		if _, e := rand.Read(salt); e != nil {
			return e
		}
		hash, e := p.password(in.Password, salt)
		if e != nil {
			return e
		}
		id = newID()
		tx, e := p.db.Begin()
		if e != nil {
			return e
		}
		defer tx.Rollback()
		if _, e = tx.Exec("INSERT INTO accounts(id,scope,login,name,salt,hash,created_at) VALUES(?,?,?,?,?,?,?)", id, scope, in.Login, in.Name, salt, hash, time.Now().Unix()); e != nil {
			return errors.New("该账号已存在")
		}
		if scope == "manager" {
			tid := newID()
			if _, e = tx.Exec("INSERT INTO merchants(id,owner,name,logo,slug,enabled) VALUES(?,?,?,?,?,0)", tid, id, in.Name, "", "shop-"+strings.ReplaceAll(tid, "-", "")[:16]); e != nil {
				return e
			}
		}
		if e = tx.Commit(); e != nil {
			return e
		}
	} else {
		var salt, expected []byte
		e := p.db.QueryRow("SELECT id,salt,hash FROM accounts WHERE scope=? AND login=?", scope, in.Login).Scan(&id, &salt, &expected)
		if e != nil {
			salt = make([]byte, 24)
			expected = make([]byte, 32)
		}
		got, err := p.password(in.Password, salt)
		if err != nil {
			return err
		}
		if e != nil || !hmac.Equal(got, expected) {
			return errors.New("账号或密码错误")
		}
	}
	if _, e := p.db.Exec("DELETE FROM portal_sessions WHERE expires<?", time.Now().Unix()); e != nil {
		return e
	}
	token := newID() + newID()
	expiry := time.Now().Add(7 * 24 * time.Hour)
	if _, e := p.db.Exec("INSERT INTO portal_sessions(id,account,scope,expires) VALUES(?,?,?,?)", fingerprint([]byte(token)), id, scope, expiry.Unix()); e != nil {
		return e
	}
	http.SetCookie(w, &http.Cookie{Name: portalCookie(scope), Value: token, Path: path, HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, Expires: expiry})
	send(w, map[string]any{"ok": true})
	return nil
}
func portalCookie(scope string) string {
	if scope == "manager" {
		return "commerce_manager"
	}
	return "commerce_customer_" + strings.ReplaceAll(scope, "-", "")
}
func (p *Portal) principal(r *http.Request, scope string) (PortalAccount, error) {
	var a PortalAccount
	c, e := r.Cookie(portalCookie(scope))
	if e != nil {
		return a, errors.New("请先登录")
	}
	e = p.db.QueryRow("SELECT a.id,a.name,a.scope FROM portal_sessions s JOIN accounts a ON a.id=s.account WHERE s.id=? AND s.scope=? AND a.scope=? AND s.expires>?", fingerprint([]byte(c.Value)), scope, scope, time.Now().Unix()).Scan(&a.ID, &a.Name, &a.Scope)
	if e != nil {
		return a, errors.New("请先登录")
	}
	return a, nil
}
func (p *Portal) logout(w http.ResponseWriter, r *http.Request, scope, path string) error {
	if c, e := r.Cookie(portalCookie(scope)); e == nil {
		if _, e = p.db.Exec("DELETE FROM portal_sessions WHERE id=? AND scope=?", fingerprint([]byte(c.Value)), scope); e != nil {
			return e
		}
	}
	http.SetCookie(w, &http.Cookie{Name: portalCookie(scope), Path: path, Value: "", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
	send(w, map[string]bool{"ok": true})
	return nil
}
func (p *Portal) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https: data:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	if r.Method != "GET" && r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	callback := strings.HasPrefix(r.URL.Path, "/commerce/provider/")
	if r.Method == "POST" && !callback && r.Header.Get("Origin") != p.base.origin() {
		w.WriteHeader(403)
		return
	}
	if e := p.route(w, r); e != nil {
		fail(w, e)
	}
}
func (p *Portal) route(w http.ResponseWriter, r *http.Request) error {
	path := strings.TrimPrefix(r.URL.Path, "/commerce")
	if path == "/health" {
		send(w, map[string]any{"version": version, "env": p.base.Environment, "service": "commerce"})
		return nil
	}
	if strings.HasPrefix(path, "/assets/") {
		return portalAsset(w, r, strings.TrimPrefix(path, "/assets/"))
	}
	if strings.HasPrefix(path, "/provider/") {
		parts := strings.Split(strings.Trim(path, "/"), "/")
		if len(parts) != 5 || parts[2] != "callback" || parts[3] != "supply" {
			return errors.New("回调入口不存在")
		}
		m, e := p.merchant("id", parts[1])
		if e != nil {
			return e
		}
		a, done, e := p.runtime(m)
		if e != nil {
			return e
		}
		defer done()
		a.serveCallback(w, r, "/callback/supply/"+parts[4])
		return nil
	}
	if strings.HasPrefix(path, "/store/") {
		return p.storefront(w, r, path)
	}
	if path == "/api/register" || path == "/api/login" {
		if r.Method != "POST" {
			return errors.New("请使用POST")
		}
		return p.account(w, r, "manager", "/commerce", strings.TrimPrefix(path, "/api/"))
	}
	if path == "/api/logout" && r.Method == "POST" {
		return p.logout(w, r, "manager", "/commerce")
	}
	if strings.HasPrefix(path, "/api/") {
		user, e := p.principal(r, "manager")
		if e != nil {
			return e
		}
		m, e := p.merchant("owner", user.ID)
		if e != nil {
			return e
		}
		if path == "/api/me" {
			send(w, map[string]any{"account": map[string]string{"id": user.ID, "name": user.Name}, "merchant": m, "entryUrl": p.cfg.PublicURL + "/store/" + m.Slug + "/", "env": p.base.Environment, "version": version})
			return nil
		}
		if path == "/api/profile" && r.Method == "POST" {
			var in struct {
				Name    string `json:"name"`
				Logo    string `json:"logo"`
				Enabled bool   `json:"enabled"`
			}
			if e = body(r, &in); e != nil {
				return e
			}
			in.Name = strings.TrimSpace(in.Name)
			if in.Name == "" || len([]rune(in.Name)) > 80 || !safePortalURL(in.Logo) {
				return errors.New("请填写名称与HTTPS Logo地址")
			}
			a, done, e := p.runtime(m)
			if e != nil {
				return e
			}
			defer done()
			if in.Enabled && !a.operator("retail").ready() {
				return errors.New("请先配置承销机器人")
			}
			_, e = p.db.Exec("UPDATE merchants SET name=?,logo=?,enabled=? WHERE id=? AND owner=?", in.Name, in.Logo, in.Enabled, m.ID, user.ID)
			if e != nil {
				return e
			}
			send(w, map[string]bool{"ok": true})
			return nil
		}
		if path == "/api/password" && r.Method == "POST" {
			return p.changePassword(w, r, user)
		}
		if path == "/api/publish-entry" && r.Method == "POST" {
			if !m.Enabled {
				return errors.New("请先发布终端店铺")
			}
			a, done, e := p.runtime(m)
			if e != nil {
				return e
			}
			defer done()
			op := a.operator("retail")
			if !op.ready() {
				return errors.New("请先配置承销机器人")
			}
			directory := &pb.ListTerminalApplicationsResp{}
			if e = a.market.Call(r.Context(), op.APIKey, "terminal_application_manage/list", &pb.TerminalApplicationRobotQuery{Robot: proto.String(op.Stall), Pagination: &hi.Pagination{Page: proto.Int32(1), Limit: proto.Int32(100)}}, directory); e != nil {
				return e
			}
			entry := p.cfg.PublicURL + "/store/" + m.Slug + "/"
			spec := &pb.TerminalApplicationSpec{Name: proto.String(m.Name), Logo: proto.String(m.Logo), EntryUrl: proto.String(entry)}
			for _, existing := range directory.List {
				if existing.Application.GetEntryUrl() == entry {
					out := &pb.TerminalApplication{}
					if e = a.market.Call(r.Context(), op.APIKey, "terminal_application_manage/update", &pb.UpdateTerminalApplicationReq{Id: existing.Id, Application: spec}, out); e != nil {
						return e
					}
					send(w, wire(out))
					return nil
				}
			}
			if directory.GetTotal() > 100 {
				return errors.New("终端入口较多，请在HiClub机器人中管理")
			}
			out := &pb.TerminalApplication{}
			e = a.market.Call(r.Context(), op.APIKey, "terminal_application_manage/create", &pb.CreateTerminalApplicationReq{Robot: proto.String(op.Stall), Application: &pb.TerminalApplicationSpec{Name: proto.String(m.Name), Logo: proto.String(m.Logo), EntryUrl: proto.String(p.cfg.PublicURL + "/store/" + m.Slug + "/")}}, out)
			if e != nil {
				return e
			}
			send(w, wire(out))
			return nil
		}
		if strings.HasPrefix(path, "/api/business/") {
			action := strings.TrimPrefix(path, "/api/business/")
			if action != "coins" && !strings.HasPrefix(action, "retail/") && !strings.HasPrefix(action, "supplier/supply/") {
				return errors.New("业务入口不存在")
			}
			a, done, e := p.runtime(m)
			if e != nil {
				return e
			}
			defer done()
			role := "retail"
			if strings.HasPrefix(action, "supplier/") {
				role = "supplier:supply"
			}
			a.mu.Lock()
			defer a.mu.Unlock()
			if action == "supplier/supply/delivery" {
				if r.Method != "POST" {
					return errors.New("请使用POST")
				}
				var in DeliveryInput
				if e = body(r, &in); e != nil {
					return e
				}
				if e = a.deliverWithInput(r.Context(), "supply", in.ID, in.Action, &in); e != nil {
					return e
				}
				send(w, map[string]bool{"ok": true})
				return nil
			}
			if action == "supplier/supply/deliver" {
				var in DeliveryInput
				if e = body(r, &in); e != nil {
					return e
				}
				if in.Action == "ship" || in.Action == "digital" {
					return errors.New("请提供物流或数字内容后交付")
				}
				if e = a.deliverWithInput(r.Context(), "supply", in.ID, in.Action, &in); e != nil {
					return e
				}
				send(w, map[string]bool{"ok": true})
				return nil
			}
			return a.serveAPI(w, withPortalPrincipal(r, role, user.ID), "/api/"+action)
		}
		return errors.New("接口不存在")
	}
	if r.Method == "GET" && (path == "" || path == "/") {
		return portalAsset(w, r, "portal.html")
	}
	http.NotFound(w, r)
	return nil
}
func safePortalURL(raw string) bool {
	u, e := url.Parse(raw)
	return e == nil && u.Scheme == "https" && u.Hostname() != "" && u.User == nil && u.Fragment == "" && len(raw) <= 2048 && !strings.ContainsAny(raw, "\r\n\t <>")
}
func (p *Portal) changePassword(w http.ResponseWriter, r *http.Request, u PortalAccount) error {
	var in struct {
		Current  string `json:"current"`
		Password string `json:"password"`
	}
	if e := body(r, &in); e != nil {
		return e
	}
	if len(in.Password) < 12 || len(in.Password) > 128 || len(in.Current) > 128 {
		return errors.New("密码需12–128位")
	}
	var salt, want []byte
	if e := p.db.QueryRow("SELECT salt,hash FROM accounts WHERE id=?", u.ID).Scan(&salt, &want); e != nil {
		return e
	}
	got, e := p.password(in.Current, salt)
	if e != nil {
		return e
	}
	if !hmac.Equal(got, want) {
		return errors.New("当前密码错误")
	}
	salt = make([]byte, 24)
	if _, e = rand.Read(salt); e != nil {
		return e
	}
	got, e = p.password(in.Password, salt)
	if e != nil {
		return e
	}
	tx, e := p.db.Begin()
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if _, e = tx.Exec("UPDATE accounts SET salt=?,hash=? WHERE id=?", salt, got, u.ID); e != nil {
		return e
	}
	if _, e = tx.Exec("DELETE FROM portal_sessions WHERE account=?", u.ID); e != nil {
		return e
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	send(w, map[string]bool{"ok": true, "loginRequired": true})
	return nil
}
func (p *Portal) storefront(w http.ResponseWriter, r *http.Request, path string) error {
	parts := strings.Split(strings.TrimPrefix(path, "/store/"), "/")
	if len(parts) < 1 {
		return errors.New("店铺不存在")
	}
	m, e := p.merchant("slug", parts[0])
	if e != nil {
		return errors.New("店铺不存在")
	}
	root := "/commerce/store/" + m.Slug
	action := strings.Join(parts[1:], "/")
	if !m.Enabled && (action == "api/register" || action == "api/catalog" || action == "api/detail" || action == "api/checkout") {
		return errors.New("店铺暂未开放，仅支持已有用户查询订单")
	}
	if action == "" && r.Method == "GET" {
		return portalAsset(w, r, "portal.html")
	}
	if action == "api/meta" {
		send(w, map[string]any{"merchant": m, "env": p.base.Environment, "version": version})
		return nil
	}
	if action == "api/register" || action == "api/login" {
		if r.Method != "POST" {
			return errors.New("请使用POST")
		}
		return p.account(w, r, m.ID, root, strings.TrimPrefix(action, "api/"))
	}
	if action == "api/logout" && r.Method == "POST" {
		return p.logout(w, r, m.ID, root)
	}
	u, e := p.principal(r, m.ID)
	if e != nil {
		return e
	}
	if action == "api/me" {
		send(w, map[string]string{"id": u.ID, "name": u.Name})
		return nil
	}
	if action == "api/password" && r.Method == "POST" {
		return p.changePassword(w, r, u)
	}
	allowed := map[string]bool{"catalog": true, "detail": true, "orders": true, "checkout": true, "refund": true, "download": true}
	op := strings.TrimPrefix(action, "api/")
	if !allowed[op] {
		return errors.New("店铺接口不存在")
	}
	a, done, e := p.runtime(m)
	if e != nil {
		return e
	}
	defer done()
	a.mu.Lock()
	defer a.mu.Unlock()
	return a.serveAPI(w, withPortalPrincipal(r, "consumer", u.ID), "/api/shop/"+op)
}
func portalAsset(w http.ResponseWriter, r *http.Request, name string) error {
	mime := map[string]string{"logo.png": "image/png", "portal.html": "text/html; charset=utf-8", "app.js": "text/javascript; charset=utf-8", "style.css": "text/css; charset=utf-8", "portal.js": "text/javascript; charset=utf-8", "portal.css": "text/css; charset=utf-8", "mug.svg": "image/svg+xml", "digital.svg": "image/svg+xml"}
	t, ok := mime[name]
	if !ok {
		http.NotFound(w, r)
		return nil
	}
	b, e := assets.ReadFile("web/" + name)
	if e != nil {
		return e
	}
	w.Header().Set("Content-Type", t)
	_, e = w.Write(b)
	return e
}
func (p *Portal) saveDelivery(merchant string, o *pb.ProductPurchaseOrder, token, content string) error {
	if token == "" || content == "" {
		return errors.New("数字交付内容不能为空")
	}
	block, e := aes.NewCipher(p.derive("delivery"))
	if e != nil {
		return e
	}
	c, e := cipher.NewGCM(block)
	if e != nil {
		return e
	}
	b, e := sealSecret(c, []byte(content), []byte(o.GetId()+":"+token))
	if e != nil {
		return e
	}
	_, e = p.db.Exec("INSERT INTO deliveries(token,merchant,order_id,buyer,content) VALUES(?,?,?,?,?) ON CONFLICT(order_id) DO NOTHING", token, merchant, o.GetId(), o.Buyer.GetDid(), b)
	return e
}
func (p *Portal) delivery(ctx context.Context, o *pb.ProductPurchaseOrder) (string, error) {
	if o.GetStatus() != pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_COMPLETE || o.Fulfillment.GetDigital().GetDeliveryId() == "" {
		return "", errors.New("数字交付尚未完成")
	}
	token := o.Fulfillment.GetDigital().GetDeliveryId()
	var b []byte
	e := p.db.QueryRowContext(ctx, "SELECT content FROM deliveries WHERE token=? AND order_id=? AND buyer=?", token, o.GetId(), o.Buyer.GetDid()).Scan(&b)
	if e != nil {
		return "", errors.New("交付不在本平台收件箱，请联系店家")
	}
	block, e := aes.NewCipher(p.derive("delivery"))
	if e != nil {
		return "", e
	}
	c, e := cipher.NewGCM(block)
	if e != nil {
		return "", e
	}
	b, e = openSecret(c, b, []byte(o.GetId()+":"+token))
	if e != nil {
		return "", e
	}
	return string(b), nil
}
