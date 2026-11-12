package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestEnvironmentProfilesRejectCrossedAndLookalikeEndpoints(t *testing.T) {
	for _, tc := range []struct {
		market, public, env string
		ok                  bool
	}{
		{"https://hiclub-http-api.hi.lan", "https://product-supplier.hi.lan/demo", "dev", true},
		{"https://hiclub-http-api.mados.net", "https://market-demo.mados.net/demo", "prod", true},
		{"https://hiclub-http-api.hi.lan", "https://market-demo.mados.net/demo", "", false},
		{"https://hiclub-http-api.mados.net", "https://product-supplier.hi.lan/demo", "", false},
		{"https://hiclub-http-api.mados.net.attacker.example", "https://market-demo.mados.net/demo", "", false},
		{"https://hiclub-http-api.mados.net", "https://market-demo.mados.net/demo/../other", "", false},
		{"https://hiclub-http-api.hi.lan", "https://product-supplier.hi.lan/demo.evil", "", false},
		{"https://hiclub-http-api.mados.net", "https://market-demo.mados.net/demo?redirect=x", "", false},
	} {
		c := Config{MarketURL: tc.market, PublicURL: tc.public}
		e := c.validateEnvironment()
		if (e == nil) != tc.ok {
			t.Fatalf("%+v: %v", tc, e)
		}
		if tc.ok && c.Environment != tc.env {
			t.Fatal(c.Environment)
		}
	}
}
func TestHostEchoIsRequiredAndMatchesMarketEnvironment(t *testing.T) {
	for _, tc := range []struct {
		body, expected string
		code           int
		ok             bool
	}{
		{"prod", "prod", 200, true}, {"dev\n", "dev", 200, true}, {"dev", "prod", 200, false},
		{"prod", "dev", 200, false}, {"", "prod", 200, false}, {"prod", "prod", 503, false},
		{"not-a-deployment", "prod", 200, false},
	} {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(tc.code); _, _ = w.Write([]byte(tc.body)) }))
		e := verifyHostEnvironment(context.Background(), srv.Client(), srv.URL, tc.expected)
		srv.Close()
		if (e == nil) != tc.ok {
			t.Fatalf("%+v: %v", tc, e)
		}
	}
	srv := httptest.NewServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) {}))
	endpoint := srv.URL
	srv.Close()
	if verifyHostEnvironment(context.Background(), http.DefaultClient, endpoint, "prod") == nil {
		t.Fatal("unavailable echo accepted")
	}
}
func TestProductionOriginAndCallbackAuthentication(t *testing.T) {
	a := appForTest(t)
	a.cfg.PublicURL = "https://market-demo.mados.net/demo"
	a.cfg.Environment = "prod"
	for _, origin := range []string{"https://market-demo.mados.net", "https://product-supplier.hi.lan", "https://market-demo.mados.net.attacker.example"} {
		r := httptest.NewRequest("POST", "/demo/health", strings.NewReader("{}"))
		r.Header.Set("Origin", origin)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		expected := 403
		if origin == a.cfg.origin() {
			expected = 200
		}
		if w.Code != expected {
			t.Fatal(origin, w.Code)
		}
	}
	r := httptest.NewRequest("POST", "/demo/callback/a/detail", strings.NewReader("{}"))
	r.Header.Set("Origin", "https://external.example")
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 401 {
		t.Fatal("callback origin exemption bypassed bearer", w.Code)
	}
}
func TestConfiguredProductionCannotInjectEnvironmentOrProviderPath(t *testing.T) {
	operator := Operator{Username: "demo", Password: strings.Repeat("x", 24), APIKey: strings.Repeat("k", 24), Stall: "stall", CallbackToken: strings.Repeat("c", 24)}
	c := Config{Listen: ":19580", Database: "/data/demo.db", PublicURL: "https://market-demo.mados.net/demo", MarketURL: "https://hiclub-http-api.mados.net", Retail: operator, Suppliers: map[string]Operator{"a": operator}}
	p := filepath.Join(t.TempDir(), "config.json")
	write := func() {
		b, e := json.Marshal(c)
		if e != nil {
			t.Fatal(e)
		}
		if e = os.WriteFile(p, b, 0600); e != nil {
			t.Fatal(e)
		}
	}
	write()
	got, e := loadConfig(p)
	if e != nil || got.Environment != "prod" {
		t.Fatal(e, got.Environment)
	}
	c.Suppliers = map[string]Operator{"../b": operator}
	write()
	if _, e = loadConfig(p); e == nil {
		t.Fatal("provider path escape accepted")
	}
}
