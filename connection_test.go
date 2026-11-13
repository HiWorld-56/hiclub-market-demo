package main

import (
	"context"
	"encoding/json"
	"errors"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"

	hi "github.com/HiWorld-56/hi-proto/go/hi"
	ai "github.com/HiWorld-56/hi-proto/go/hi/ai"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
)

const connectionTestKey = "controlled-synthetic-user-key-only"

func connectionMarket(t *testing.T, a *App) {
	t.Helper()
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		if path != "agent/list" || key != connectionTestKey {
			return errors.New("invalid " + key)
		}
		ids := in.(*ai.ListAgentsReq).Agents
		r := out.(*pb.ListAgentsResp)
		for _, id := range []string{"b", "c", "software"} {
			if len(ids) > 0 && ids[0] != id {
				continue
			}
			typ := "robot"
			if id == "software" {
				typ = "assistant"
			}
			r.Agents = append(r.Agents, &ai.AgentInfo{Base: &hi.Entity{Did: id, Name: proto.String("授权机器人 " + id), Type: proto.String(typ), Avatar: proto.String("https://example.org/avatar"), Update: proto.Int64(12345)}, Note: proto.String("private-agent-note")})
		}
		return nil
	}}
}
func TestConnectionEmptyBootstrapAndPartialCredentialRejected(t *testing.T) {
	c := Config{Listen: ":19580", Database: "/data/demo.db", MarketURL: "https://hiclub-http-api.mados.net", PublicURL: "https://market-demo.mados.net/demo", Retail: Operator{Username: "retail", Password: strings.Repeat("p", 24)}, Suppliers: map[string]Operator{"a": {Username: "supplier", Password: strings.Repeat("s", 24), CallbackToken: strings.Repeat("c", 24)}}}
	p := filepath.Join(t.TempDir(), "config.json")
	write := func() {
		b, _ := json.Marshal(c)
		if e := os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	write()
	got, e := loadConfig(p)
	if e != nil || got.Retail.ready() {
		t.Fatal(e)
	}
	c.Retail.APIKey = connectionTestKey
	write()
	if _, e = loadConfig(p); e == nil {
		t.Fatal("half-configured credential accepted")
	}
	c.Retail.APIKey = ""
	c.Retail.Password = ""
	write()
	if _, e = loadConfig(p); e == nil {
		t.Fatal("unauthenticated bootstrap accepted")
	}
}
func TestConnectionSaveRejectsForeignSoftwareAndInvalidKey(t *testing.T) {
	a := appForTest(t)
	connectionMarket(t, a)
	for _, in := range []ConnectionInput{{connectionTestKey, "foreign"}, {connectionTestKey, "software"}, {"bad-key", "b"}} {
		if e := a.saveConnection(context.Background(), "retail", in); e == nil {
			t.Fatal("unauthorized configuration accepted", in.Stall)
		}
	}
	if a.operator("retail").APIKey != "retail-key" {
		t.Fatal("failed validation changed live key")
	}
	if e := a.saveConnection(context.Background(), "supplier:unknown", ConnectionInput{connectionTestKey, "c"}); e == nil {
		t.Fatal("unknown role accepted")
	}
}
func TestConnectionPersistsEntityRestartsAndNeverReturnsSecret(t *testing.T) {
	a := appForTest(t)
	connectionMarket(t, a)
	if e := a.saveConnection(context.Background(), "retail", ConnectionInput{connectionTestKey, "b"}); e != nil {
		t.Fatal(e)
	}
	restarted := &App{cfg: a.cfg, store: a.store, market: a.market}
	if e := restarted.loadConnections(); e != nil {
		t.Fatal(e)
	}
	if restarted.operator("retail").APIKey != connectionTestKey {
		t.Fatal("credential not restored")
	}
	body, _ := json.Marshal(restarted.connectionView("retail"))
	if strings.Contains(string(body), connectionTestKey) || strings.Contains(string(body), "private-agent-note") {
		t.Fatal("private credential/config exposed")
	}
	var view struct{ Stall json.RawMessage }
	if e := json.Unmarshal(body, &view); e != nil {
		t.Fatal(e)
	}
	entity := &hi.Entity{}
	if e := unwire(view.Stall, entity); e != nil || entity.GetName() != "授权机器人 b" || entity.GetUpdate() != 12345 || entity.GetAvatar() == "" {
		t.Fatal("Entity semantics lost", e)
	}
	if restarted.operator("supplier:a").APIKey != "supplier-key" {
		t.Fatal("retail update changed supplier")
	}
}
func TestConnectionHistoryFollowsStallAndKeyCanRotate(t *testing.T) {
	a := appForTest(t)
	connectionMarket(t, a)
	if e := a.store.put("retail_orders", "old", "consumer", RetailOrder{ID: "old"}); e != nil {
		t.Fatal(e)
	}
	if e := a.saveConnection(context.Background(), "retail", ConnectionInput{connectionTestKey, "c"}); e == nil {
		t.Fatal("historical orders reassigned to another stall")
	}
	if e := a.saveConnection(context.Background(), "retail", ConnectionInput{connectionTestKey, "b"}); e != nil {
		t.Fatal("same stall key rotation blocked", e)
	}
	if e := a.store.put("operations", "upload:a:unknown", "a", Operation{}); e != nil {
		t.Fatal(e)
	}
	if e := a.saveConnection(context.Background(), "supplier:a", ConnectionInput{connectionTestKey, "b"}); e == nil {
		t.Fatal("unknown upload moved to a different stall")
	}
	if e := a.saveConnection(context.Background(), "supplier:a", ConnectionInput{connectionTestKey, "c"}); e != nil {
		t.Fatal(e)
	}
}
func TestConnectionEndpointsRequireOwnRoleAndFilterPrivateAgentInfo(t *testing.T) {
	a := appForTest(t)
	connectionMarket(t, a)
	w := httptest.NewRecorder()
	r := httptest.NewRequest("POST", "/demo/api/retail/connection", strings.NewReader("{}"))
	a.ServeHTTP(w, r)
	if w.Code == 200 {
		t.Fatal("anonymous settings accepted")
	}
	w = httptest.NewRecorder()
	if _, e := a.newSession(w, "supplier:a"); e != nil {
		t.Fatal(e)
	}
	cookie := w.Result().Cookies()[0]
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/demo/api/supplier/b/robots", strings.NewReader("{}"))
	r.AddCookie(cookie)
	a.ServeHTTP(w, r)
	if w.Code == 200 {
		t.Fatal("cross supplier settings accepted")
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/demo/api/supplier/a/robots", strings.NewReader("{\"apiKey\":\""+connectionTestKey+"\"}"))
	r.AddCookie(cookie)
	a.ServeHTTP(w, r)
	if w.Code != 200 || strings.Contains(w.Body.String(), "software") || strings.Contains(w.Body.String(), "private-agent-note") || strings.Contains(w.Body.String(), connectionTestKey) {
		t.Fatal("filtered directory leaked", w.Code)
	}
	if !strings.Contains(w.Body.String(), "update") {
		t.Fatal("Entity update omitted")
	}
}
func TestUnconfiguredDemoBlocksTradingAndAuthenticatedCallback(t *testing.T) {
	a := appForTest(t)
	a.connections = nil
	a.cfg.Retail.APIKey = ""
	a.cfg.Retail.Stall = ""
	v := a.cfg.Suppliers["a"]
	v.APIKey = ""
	v.Stall = ""
	a.cfg.Suppliers["a"] = v
	a.market = fakeMarket{func(string, string, proto.Message, proto.Message) error {
		t.Fatal("unconfigured market call")
		return nil
	}}
	w := httptest.NewRecorder()
	r := httptest.NewRequest("GET", "/demo/api/shop/catalog", nil)
	a.ServeHTTP(w, r)
	if w.Code != 200 || strings.TrimSpace(w.Body.String()) != "[]" {
		t.Fatal(w.Code, w.Body.String())
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/demo/callback/a/detail", strings.NewReader("{}"))
	r.Header.Set("Authorization", "Bearer callback-a")
	a.ServeHTTP(w, r)
	if w.Code != 503 {
		t.Fatal("unconfigured callback accepted", w.Code)
	}
	w = httptest.NewRecorder()
	if _, e := a.newSession(w, "retail"); e != nil {
		t.Fatal(e)
	}
	cookie := w.Result().Cookies()[0]
	w = httptest.NewRecorder()
	r = httptest.NewRequest("GET", "/demo/api/retail/me", nil)
	r.AddCookie(cookie)
	a.ServeHTTP(w, r)
	if w.Code != 200 || !strings.Contains(w.Body.String(), "\"configured\":false") {
		t.Fatal("setup page not available", w.Code)
	}
	w = httptest.NewRecorder()
	r = httptest.NewRequest("POST", "/demo/api/retail/join", strings.NewReader("{}"))
	r.AddCookie(cookie)
	a.ServeHTTP(w, r)
	if w.Code == 200 {
		t.Fatal("unconfigured join accepted")
	}
}
func TestConnectionConcurrentReadersAndCorruptStartup(t *testing.T) {
	a := appForTest(t)
	connectionMarket(t, a)
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for j := 0; j < 10; j++ {
				_ = a.operator("retail")
				_ = a.connectionView("retail")
			}
		}()
	}
	if e := a.saveConnection(context.Background(), "retail", ConnectionInput{connectionTestKey, "b"}); e != nil {
		t.Fatal(e)
	}
	wg.Wait()
	if e := a.store.put("connections", "retail", "retail", MarketConnection{Role: "retail", APIKey: connectionTestKey}); e != nil {
		t.Fatal(e)
	}
	if e := a.loadConnections(); e == nil {
		t.Fatal("corrupt saved state silently fell back")
	}
}
