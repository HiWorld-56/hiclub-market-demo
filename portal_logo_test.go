package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/url"
	"strings"
	"testing"
)

func profileMultipart(t *testing.T, p *Portal, c *http.Cookie, name string, content []byte) *httptest.ResponseRecorder {
	t.Helper()
	var b bytes.Buffer
	m := multipart.NewWriter(&b)
	m.WriteField("name", name)
	if content != nil {
		f, e := m.CreateFormFile("logo", "logo.png")
		if e != nil {
			t.Fatal(e)
		}
		f.Write(content)
	}
	m.Close()
	r := httptest.NewRequest("POST", "https://product-supplier.hi.lan/commerce/api/profile", &b)
	r.Header.Set("Content-Type", m.FormDataContentType())
	r.Header.Set("Origin", "https://product-supplier.hi.lan")
	if c != nil {
		r.AddCookie(c)
	}
	w := httptest.NewRecorder()
	p.ServeHTTP(w, r)
	return w
}
func logoPNG(t *testing.T, red uint8) []byte {
	t.Helper()
	i := image.NewRGBA(image.Rect(0, 0, 8, 8))
	i.Set(0, 0, color.RGBA{R: red, A: 255})
	var b bytes.Buffer
	if e := png.Encode(&b, i); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}
func TestPortalLogoUploadOwnershipPersistenceAndReplacement(t *testing.T) {
	p := portalForTest(t)
	c := portalRegister(t, p, "/commerce", "logo.manager")
	other := portalRegister(t, p, "/commerce", "other.manager")
	raw := logoPNG(t, 255)
	if w := profileMultipart(t, p, c, "我的应用", raw); w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(c)
	u, e := p.principal(r, "manager")
	if e != nil {
		t.Fatal(e)
	}
	m, e := p.merchant("owner", u.ID)
	if e != nil || m.Name != "我的应用" || !strings.Contains(m.Logo, "/assets/logos/"+m.ID+"/") {
		t.Fatal(m, e)
	}
	old := m.Logo
	get := func(logo string) *httptest.ResponseRecorder {
		t.Helper()
		parsed, e := url.Parse(logo)
		if e != nil {
			t.Fatal(e)
		}
		w := httptest.NewRecorder()
		p.ServeHTTP(w, httptest.NewRequest("GET", parsed.Path, nil))
		return w
	}
	w := get(old)
	if w.Code != 200 || !bytes.Equal(w.Body.Bytes(), raw) || w.Header().Get("Content-Type") != "image/png" || !strings.Contains(w.Header().Get("Cache-Control"), "immutable") {
		t.Fatal("logo not loadable", w.Code)
	}
	// No-file save retains logo; browser cancel never uploads anything.
	if w := profileMultipart(t, p, c, "改名", nil); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	m, _ = p.merchant("owner", u.ID)
	if m.Logo != old {
		t.Fatal("lost saved logo")
	}
	// Another authenticated manager can update only its own merchant.
	if w := profileMultipart(t, p, other, "另一应用", logoPNG(t, 100)); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	m, _ = p.merchant("owner", u.ID)
	if m.Logo != old || m.Name != "改名" {
		t.Fatal("cross-merchant modification")
	}
	if w := profileMultipart(t, p, c, "已更换", logoPNG(t, 42)); w.Code != 200 {
		t.Fatal(w.Body.String())
	}
	m, _ = p.merchant("owner", u.ID)
	if m.Logo == old {
		t.Fatal("replacement missing")
	}
	// Published robot entries may still use previous immutable URLs.
	if w := get(old); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), raw) {
		t.Fatal("old registered logo broken")
	}
	// Persisted public assets work after a real database close/open.
	p.close()
	if e = p.open(); e != nil {
		t.Fatal(e)
	}
	if w := get(m.Logo); w.Code != 200 || !bytes.Equal(w.Body.Bytes(), logoPNG(t, 42)) {
		t.Fatal("logo lost after restart")
	}
}
func TestPortalLogoRejectsInvalidAndUnauthenticatedUploads(t *testing.T) {
	p := portalForTest(t)
	c := portalRegister(t, p, "/commerce", "logo.reject")
	for _, data := range [][]byte{[]byte("<html><script>alert(1)</script></html>"), []byte("<svg xmlns='http://www.w3.org/2000/svg'></svg>"), logoPNG(t, 1)[:25], bytes.Repeat([]byte("x"), portalLogoLimit+1)} {
		w := profileMultipart(t, p, c, "bad", data)
		if w.Code == 200 {
			t.Fatal("invalid image accepted")
		}
	}
	if w := profileMultipart(t, p, c, "", logoPNG(t, 1)); w.Code == 200 {
		t.Fatal("empty name accepted")
	}
	if w := profileMultipart(t, p, nil, "no auth", logoPNG(t, 1)); w.Code == 200 {
		t.Fatal("anonymous upload accepted")
	}
	var count int
	if e := p.db.QueryRow("SELECT COUNT(*) FROM merchant_logos").Scan(&count); e != nil || count != 0 {
		t.Fatal("rejected uploads persisted", count, e)
	}
	// Existing JSON profile clients continue to save their data correctly.
	w := portalCall(p, "/commerce/api/profile", "POST", map[string]any{"name": "JSON名称", "logo": "https://example.com/logo.png", "enabled": false}, c)
	if w.Code != 200 {
		t.Fatal(w.Code, w.Body.String())
	}
	if e := p.db.QueryRow("SELECT COUNT(*) FROM merchants WHERE name=? AND logo=?", "JSON名称", "https://example.com/logo.png").Scan(&count); e != nil || count != 1 {
		t.Fatal("JSON update lost", count, e)
	}
}
