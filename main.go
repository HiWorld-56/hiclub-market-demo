package main

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
	"log"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"sync"
	"syscall"
	"time"
)

//go:embed web/*
var assets embed.FS

type App struct {
	cfg          Config
	store        *Store
	market       Market
	mu           sync.Mutex
	jobMu        sync.Mutex
	connectionMu sync.RWMutex
	connections  map[string]MarketConnection
	deliveries   *Portal
	merchantID   string
}

func unwire(b []byte, m proto.Message) error { return protojson.Unmarshal(b, m) }
func main() {
	config := flag.String("config", "config.json", "私有配置文件")
	portalConfig := flag.String("portal-config", "", "供应与终端应用私有配置")
	flag.Parse()
	if *portalConfig != "" {
		if e := runPortal(*portalConfig); e != nil {
			log.Fatal(e)
		}
		return
	}
	c, e := loadConfig(*config)
	if e != nil {
		log.Fatal(e)
	}
	if e = checkHost(c); e != nil {
		log.Fatal(e)
	}
	store, e := openStore(c.Database)
	if e != nil {
		log.Fatal(e)
	}
	defer store.db.Close()
	market, e := newMarket(c)
	if e != nil {
		log.Fatal(e)
	}
	a := &App{cfg: c, store: store, market: market}
	if e = a.loadConnections(); e != nil {
		log.Fatal(e)
	}
	srv := &http.Server{Addr: c.Listen, Handler: a, ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 90 * time.Second, IdleTimeout: 60 * time.Second}
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	go func() {
		<-stop
		ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
		defer cancel()
		_ = srv.Shutdown(ctx)
	}()
	log.Printf("market-demo %s listening %s (%s)", version, c.Listen, c.Environment)
	if e = srv.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
		log.Fatal(e)
	}
}
func send(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, e error) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(http.StatusBadRequest)
	send(w, map[string]any{"error": e.Error()})
}
func body(r *http.Request, out any) error {
	dec := json.NewDecoder(http.MaxBytesReader(nil, r.Body, 3<<20))
	dec.DisallowUnknownFields()
	return dec.Decode(out)
}
func (a *App) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", "no-store")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.Header().Set("Referrer-Policy", "same-origin")
	w.Header().Set("X-Frame-Options", "DENY")
	w.Header().Set("Content-Security-Policy", "default-src 'self'; img-src 'self' https: data:; style-src 'self'; script-src 'self'; connect-src 'self'; frame-ancestors 'none'; base-uri 'none'; form-action 'self'")
	if r.Method != "GET" && r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	if r.Method == "POST" {
		// Cookie入口限同源；供应链回调另用专用Bearer，不使用浏览器Cookie。
		origin := r.Header.Get("Origin")
		if origin != "" && !strings.HasPrefix(r.URL.Path, "/demo/callback/") && origin != a.cfg.origin() {
			w.WriteHeader(403)
			return
		}
	}
	p := strings.TrimPrefix(r.URL.Path, "/demo")
	if p == "/health" {
		send(w, map[string]any{"version": version, "env": a.cfg.Environment})
		return
	}
	if strings.HasPrefix(p, "/callback/") {
		a.serveCallback(w, r, p)
		return
	}
	if strings.HasPrefix(p, "/api/") {
		// 串行化本地状态迁移；跨服务操作保留稳定输入，不以锁代替远端幂等。
		a.mu.Lock()
		defer a.mu.Unlock()
		if e := a.serveAPI(w, r, p); e != nil {
			fail(w, e)
		}
		return
	}
	if r.Method != "GET" {
		w.WriteHeader(405)
		return
	}
	var name string
	switch p {
	case "/", "/shop", "/retail":
		name = "index.html"
	case "/app.js":
		name = "app.js"
	case "/style.css":
		name = "style.css"
	case "/images/mug.svg":
		name = "mug.svg"
	case "/images/digital.svg":
		name = "digital.svg"
	default:
		if strings.HasPrefix(p, "/supplier/") {
			name = "index.html"
		} else {
			http.NotFound(w, r)
			return
		}
	}
	b, e := assets.ReadFile("web/" + name)
	if e != nil {
		http.NotFound(w, r)
		return
	}
	if strings.HasSuffix(name, ".svg") {
		w.Header().Set("Content-Type", "image/svg+xml")
	} else if name == "style.css" {
		w.Header().Set("Content-Type", "text/css; charset=utf-8")
	} else if name == "app.js" {
		w.Header().Set("Content-Type", "text/javascript; charset=utf-8")
	} else {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
	}
	_, _ = w.Write(b)
}
func (a *App) serveCallback(w http.ResponseWriter, r *http.Request, path string) {
	if r.Method != "POST" {
		w.WriteHeader(405)
		return
	}
	parts := strings.Split(strings.Trim(path, "/"), "/")
	if len(parts) != 3 {
		http.NotFound(w, r)
		return
	}
	provider, kind := parts[1], parts[2]
	_, ok := a.cfg.Suppliers[provider]
	cfg := a.operator("supplier:" + provider)
	if !ok || !constantEqual(r.Header.Get("Authorization"), "Bearer "+cfg.CallbackToken) {
		w.WriteHeader(401)
		return
	}
	if !cfg.ready() {
		w.WriteHeader(http.StatusServiceUnavailable)
		return
	}
	var raw json.RawMessage
	if e := body(r, &raw); e != nil {
		fail(w, e)
		return
	}
	if kind == "detail" {
		req := &pb.GetProductReq{}
		if e := unwire(raw, req); e != nil {
			fail(w, e)
			return
		}
		out, e := a.supplierDetail(provider, req.GetId())
		if e != nil {
			fail(w, e)
			return
		}
		send(w, wire(out))
		return
	}
	if kind != "fulfillment" {
		http.NotFound(w, r)
		return
	}
	in := supplierRequest()
	if e := unwire(raw, in); e != nil {
		fail(w, e)
		return
	}
	a.jobMu.Lock()
	defer a.jobMu.Unlock()
	out, e := a.callback(r.Context(), provider, in)
	if e != nil {
		fail(w, e)
		return
	}
	send(w, wire(out))
}

func mustID(r *http.Request) (string, error) {
	id := r.URL.Query().Get("id")
	if id == "" {
		return "", fmt.Errorf("缺少ID")
	}
	return id, nil
}
