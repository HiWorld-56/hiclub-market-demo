package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
	"net/http"
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"
)

func portalForTest(t *testing.T) *Portal {
	t.Helper()
	p := &Portal{cfg: PortalConfig{DataDir: t.TempDir(), PublicURL: "https://product-supplier.hi.lan/commerce"}, base: Config{Environment: "dev", PublicURL: "https://product-supplier.hi.lan/demo"}, key: bytes.Repeat([]byte{7}, 32)}
	if e := p.open(); e != nil {
		t.Fatal(e)
	}
	t.Cleanup(p.close)
	return p
}
func portalCall(p *Portal, path, method string, v any, cookie *http.Cookie) *httptest.ResponseRecorder {
	var raw []byte
	if v != nil {
		raw, _ = json.Marshal(v)
	}
	r := httptest.NewRequest(method, "https://product-supplier.hi.lan"+path, bytes.NewReader(raw))
	r.Header.Set("Origin", "https://product-supplier.hi.lan")
	if cookie != nil {
		r.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	p.ServeHTTP(w, r)
	return w
}
func portalRegister(t *testing.T, p *Portal, root, login string) *http.Cookie {
	t.Helper()
	w := portalCall(p, root+"/api/register", "POST", map[string]any{"login": login, "password": "controlled-password-123", "name": login}, nil)
	if w.Code != 200 || strings.Contains(w.Body.String(), "\"error\"") {
		t.Fatal(w.Code, w.Body.String())
	}
	cs := w.Result().Cookies()
	if len(cs) != 1 {
		t.Fatal("missing cookie")
	}
	if !cs[0].Secure || !cs[0].HttpOnly || cs[0].SameSite != http.SameSiteStrictMode {
		t.Fatal("unsafe cookie")
	}
	return cs[0]
}
func TestPortalManagersCredentialsAndBusinessIsolation(t *testing.T) {
	p := portalForTest(t)
	c1 := portalRegister(t, p, "/commerce", "merchant.one")
	c2 := portalRegister(t, p, "/commerce", "merchant.two")
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(c1)
	u, e := p.principal(r, "manager")
	if e != nil {
		t.Fatal(e)
	}
	m, e := p.merchant("owner", u.ID)
	if e != nil {
		t.Fatal(e)
	}
	a, done, e := p.runtime(m)
	if e != nil {
		t.Fatal(e)
	}
	connectionMarket(t, a)
	w := portalCall(p, "/commerce/api/business/retail/connection", "POST", ConnectionInput{connectionTestKey, "b"}, c1)
	if strings.Contains(w.Body.String(), "\"error\"") {
		t.Fatal(w.Body.String())
	}
	var raw []byte
	if e = a.store.db.QueryRow("SELECT payload FROM connections WHERE id='retail'").Scan(&raw); e != nil {
		t.Fatal(e)
	}
	if bytes.Contains(raw, []byte(connectionTestKey)) || json.Valid(raw) {
		t.Fatal("credential stored as plaintext")
	}
	done()
	p.mu.Lock()
	a.store.db.Close()
	delete(p.runtimes, m.ID)
	p.mu.Unlock()
	a, done, e = p.runtime(m)
	if e != nil {
		t.Fatal(e)
	}
	defer done()
	if a.operator("retail").APIKey != connectionTestKey || a.operator("retail").Stall != "b" {
		t.Fatal("encrypted restart lost connection")
	}
	w = portalCall(p, "/commerce/api/business/retail/connection", "GET", nil, c2)
	if strings.Contains(w.Body.String(), "\"configured\":true") || strings.Contains(w.Body.String(), connectionTestKey) {
		t.Fatal("cross merchant credential leak")
	}
	w = portalCall(p, "/commerce/api/business/retail/connection", "POST", map[string]string{"apiKey": connectionTestKey, "stall": "b", "merchant": m.ID}, c2)
	if !strings.Contains(w.Body.String(), "配置格式无效") {
		t.Fatal("client tenant override accepted", w.Body.String())
	}
}
func TestPortalConsumerAccountsSurviveLoginAndAreScopedToStore(t *testing.T) {
	p := portalForTest(t)
	mc := portalRegister(t, p, "/commerce", "merchant.shop")
	req := httptest.NewRequest("GET", "/", nil)
	req.AddCookie(mc)
	u, _ := p.principal(req, "manager")
	m, _ := p.merchant("owner", u.ID)
	_, e := p.db.Exec("UPDATE merchants SET enabled=1 WHERE id=?", m.ID)
	if e != nil {
		t.Fatal(e)
	}
	root := "/commerce/store/" + m.Slug
	c := portalRegister(t, p, root, "customer.one")
	req = httptest.NewRequest("GET", "/", nil)
	req.AddCookie(c)
	customer, e := p.principal(req, m.ID)
	if e != nil {
		t.Fatal(e)
	}
	a, done, e := p.runtime(m)
	if e != nil {
		t.Fatal(e)
	}
	defer done()
	a.cfg.Retail = Operator{APIKey: "local-test", Stall: "b"}
	owner := fingerprint([]byte(customer.ID))
	order := RetailOrder{ID: "retail-one", Consumer: owner, RequestUUID: newID(), RetailPaid: true}
	if e = a.store.put("retail_orders", owner+":"+order.RequestUUID, owner, order); e != nil {
		t.Fatal(e)
	}
	w := portalCall(p, root+"/api/orders", "GET", nil, c)
	if !strings.Contains(w.Body.String(), "retail-one") {
		t.Fatal(w.Body.String())
	}
	portalCall(p, root+"/api/logout", "POST", map[string]any{}, c)
	w = portalCall(p, root+"/api/orders", "GET", nil, c)
	if !strings.Contains(w.Body.String(), "请先登录") {
		t.Fatal("revoked session accepted")
	}
	w = portalCall(p, root+"/api/login", "POST", map[string]string{"login": "customer.one", "password": "controlled-password-123"}, nil)
	if len(w.Result().Cookies()) != 1 {
		t.Fatal(w.Body.String())
	}
	c = w.Result().Cookies()[0]
	w = portalCall(p, root+"/api/orders", "GET", nil, c)
	if !strings.Contains(w.Body.String(), "retail-one") {
		t.Fatal("order not stable across login", w.Body.String())
	}
	other := portalRegister(t, p, root, "customer.two")
	w = portalCall(p, root+"/api/orders", "GET", nil, other)
	if strings.Contains(w.Body.String(), "retail-one") {
		t.Fatal("other customer saw order")
	}
	w = portalCall(p, root+"/api/refund", "POST", map[string]string{"id": "retail-one"}, other)
	if !strings.Contains(w.Body.String(), "无权访问") {
		t.Fatal("cross customer refund", w.Body.String())
	}
	w = portalCall(p, "/commerce/api/me", "GET", nil, c)
	if !strings.Contains(w.Body.String(), "请先登录") {
		t.Fatal("customer became manager")
	}
}
func TestPortalOriginPasswordAndAuthenticationLimits(t *testing.T) {
	p := portalForTest(t)
	c := portalRegister(t, p, "/commerce", "merchant.auth")
	r := httptest.NewRequest("POST", "/commerce/api/profile", strings.NewReader("{}"))
	r.AddCookie(c)
	w := httptest.NewRecorder()
	p.ServeHTTP(w, r)
	if w.Code != 403 {
		t.Fatal("missing origin accepted")
	}
	w = portalCall(p, "/commerce/api/password", "POST", map[string]string{"current": "controlled-password-123", "password": "new-controlled-password-123"}, c)
	if strings.Contains(w.Body.String(), "\"error\"") {
		t.Fatal(w.Body.String())
	}
	w = portalCall(p, "/commerce/api/me", "GET", nil, c)
	if !strings.Contains(w.Body.String(), "请先登录") {
		t.Fatal("password change did not revoke session")
	}
	for i := 0; i < 15; i++ {
		if e := p.authBudget("manager", "bounded-test"); e != nil {
			t.Fatal(i, e)
		}
	}
	if e := p.authBudget("manager", "bounded-test"); e == nil {
		t.Fatal("auth budget unbounded")
	}
}
func TestPortalDigitalDeliveryChecksPurchaseAndBuyer(t *testing.T) {
	p := portalForTest(t)
	o := fixtureOrder()
	o.Status = pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_COMPLETE.Enum()
	o.Fulfillment = &pb.ProductFulfillment{Result: &pb.ProductFulfillment_Digital{Digital: &pb.ProductDigitalDelivery{DeliveryId: proto.String("opaque-delivery")}}}
	if e := p.saveDelivery("supplier", o, "opaque-delivery", "private digital content"); e != nil {
		t.Fatal(e)
	}
	content, e := p.delivery(context.Background(), o)
	if e != nil || content != "private digital content" {
		t.Fatal(content, e)
	}
	other := proto.Clone(o).(*pb.ProductPurchaseOrder)
	other.Buyer.Did = "unrelated"
	if _, e = p.delivery(context.Background(), other); e == nil {
		t.Fatal("cross buyer delivery")
	}
	other = proto.Clone(o).(*pb.ProductPurchaseOrder)
	other.Id = proto.String("other-order")
	if _, e = p.delivery(context.Background(), other); e == nil {
		t.Fatal("cross order delivery")
	}
	var raw []byte
	p.db.QueryRow("SELECT content FROM deliveries").Scan(&raw)
	if bytes.Contains(raw, []byte(content)) {
		t.Fatal("delivery not encrypted")
	}
}
func TestPortalStorefrontNeedsPublishedShopAndCustomerLogin(t *testing.T) {
	p := portalForTest(t)
	c := portalRegister(t, p, "/commerce", "merchant.closed")
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(c)
	u, _ := p.principal(r, "manager")
	m, _ := p.merchant("owner", u.ID)
	w := portalCall(p, "/commerce/store/"+m.Slug+"/api/catalog", "GET", nil, nil)
	if !strings.Contains(w.Body.String(), "暂未开放") {
		t.Fatal("unpublished shop exposed")
	}
	p.db.Exec("UPDATE merchants SET enabled=1 WHERE id=?", m.ID)
	w = portalCall(p, "/commerce/store/"+m.Slug+"/api/catalog", "GET", nil, c)
	if !strings.Contains(w.Body.String(), "请先登录") {
		t.Fatal("manager cookie grants customer login")
	}
}

func TestPortalCustomerCookieCannotCrossStoreEvenWithForgedCookieName(t *testing.T) {
	p := portalForTest(t)
	for _, login := range []string{"store.first", "store.second"} {
		portalRegister(t, p, "/commerce", login)
	}
	var merchantIDs, slugs []string
	rows, e := p.db.Query("SELECT id,slug FROM merchants ORDER BY id")
	if e != nil {
		t.Fatal(e)
	}
	for rows.Next() {
		var id, slug string
		if e = rows.Scan(&id, &slug); e != nil {
			t.Fatal(e)
		}
		merchantIDs = append(merchantIDs, id)
		slugs = append(slugs, slug)
	}
	rows.Close()
	if _, e = p.db.Exec("UPDATE merchants SET enabled=1"); e != nil {
		t.Fatal(e)
	}
	first := portalRegister(t, p, "/commerce/store/"+slugs[0], "same.customer")
	other := portalRegister(t, p, "/commerce/store/"+slugs[1], "same.customer")
	if first.Value == other.Value {
		t.Fatal("shared session")
	}
	forged := *first
	forged.Name = portalCookie(merchantIDs[1])
	w := portalCall(p, "/commerce/store/"+slugs[1]+"/api/me", "GET", nil, &forged)
	if !strings.Contains(w.Body.String(), "请先登录") {
		t.Fatal("cross-store customer cookie accepted", w.Body.String())
	}
}
func TestPortalPublicCatalogPaginatesBeyondOnePage(t *testing.T) {
	p := portalForTest(t)
	manager := portalRegister(t, p, "/commerce", "store.paginated")
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(manager)
	u, _ := p.principal(r, "manager")
	m, _ := p.merchant("owner", u.ID)
	if _, e := p.db.Exec("UPDATE merchants SET enabled=1 WHERE id=?", m.ID); e != nil {
		t.Fatal(e)
	}
	a, done, e := p.runtime(m)
	if e != nil {
		t.Fatal(e)
	}
	defer done()
	a.cfg.Retail = Operator{Stall: "b", APIKey: "controlled"}
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		if path != "product_market_directory/list_stall_listings" || key != "controlled" {
			t.Fatal(key, path)
		}
		req := in.(*pb.ListProductsReq)
		if req.GetStall() != "b" || req.Pagination.GetLimit() != 20 {
			t.Fatal(req)
		}
		result := &pb.ListProductListingsResp{Total: proto.Int64(43)}
		start := int(req.Pagination.GetPage()-1) * 20
		for i := start; i < start+20 && i < 43; i++ {
			l := fixtureListing()
			l.Product.Id = proto.String(fmt.Sprintf("product-%03d", i))
			l.Product.Info.Pricing.CnyAmount = proto.String("1.00")
			if i%2 == 0 {
				l.Stall.Did = "b"
			}
			result.List = append(result.List, l)
		}
		proto.Merge(out, result)
		return nil
	}}
	// A single local price override must not truncate the live 43-item market catalogue.
	if e = a.store.put("catalog", "product-000", "retail", CatalogItem{ProductID: "product-000", UnitCents: 199, Enabled: true}); e != nil {
		t.Fatal(e)
	}
	root := "/commerce/store/" + m.Slug
	customer := portalRegister(t, p, root, "customer.paged")
	seen := map[string]bool{}
	for page, n := range []int{20, 20, 3} {
		w := portalCall(p, root+"/api/catalog?page="+strconv.Itoa(page+1), "GET", nil, customer)
		var list []struct {
			Listing struct {
				Product struct {
					ID string `json:"id"`
				} `json:"product"`
			} `json:"listing"`
		}
		if e = json.Unmarshal(w.Body.Bytes(), &list); e != nil || len(list) != n {
			t.Fatal(page, w.Body.String(), e)
		}
		for _, v := range list {
			if seen[v.Listing.Product.ID] {
				t.Fatal("repeated page item")
			}
			seen[v.Listing.Product.ID] = true
		}
	}
	if len(seen) != 43 {
		t.Fatal("catalog truncated")
	}
}

func TestCompletedRetailOrderCannotRegisterRefundIntent(t *testing.T) {
	a := appForTest(t)
	o := fixtureOrder()
	o.Status = pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_COMPLETE.Enum()
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		if path != "product_trade/get" {
			t.Fatalf("unexpected mutation: %s", path)
		}
		proto.Merge(out, o)
		return nil
	}}
	retail := RetailOrder{ID: "complete-retail", Consumer: "customer", RequestUUID: newID(), RetailPaid: true, Group: encode(&pb.ProductPurchaseGroup{Orders: []*pb.ProductPurchaseOrder{o}})}
	key := retail.Consumer + ":" + retail.RequestUUID
	if e := a.store.put("retail_orders", key, retail.Consumer, retail); e != nil {
		t.Fatal(e)
	}
	if _, e := a.requestRetailRefund(context.Background(), retail.ID, retail.Consumer); e == nil {
		t.Fatal("completed order accepted refund")
	}
	var saved RetailOrder
	if e := a.store.get("retail_orders", key, &saved); e != nil {
		t.Fatal(e)
	}
	if saved.RefundRequested {
		t.Fatal("rejected refund persisted as requested")
	}
}

func TestPausedStorePreservesExistingConsumerOrderAccess(t *testing.T) {
	p := portalForTest(t)
	manager := portalRegister(t, p, "/commerce", "store.paused")
	r := httptest.NewRequest("GET", "/", nil)
	r.AddCookie(manager)
	u, _ := p.principal(r, "manager")
	m, _ := p.merchant("owner", u.ID)
	p.db.Exec("UPDATE merchants SET enabled=1 WHERE id=?", m.ID)
	root := "/commerce/store/" + m.Slug
	consumer := portalRegister(t, p, root, "buyer.paused")
	r = httptest.NewRequest("GET", "/", nil)
	r.AddCookie(consumer)
	buyer, _ := p.principal(r, m.ID)
	a, done, e := p.runtime(m)
	if e != nil {
		t.Fatal(e)
	}
	defer done()
	a.cfg.Retail = Operator{Stall: "b", APIKey: "controlled"}
	owner := fingerprint([]byte(buyer.ID))
	o := RetailOrder{ID: "past-purchase", Consumer: owner, RequestUUID: newID(), RetailPaid: true}
	if e = a.store.put("retail_orders", owner+":"+o.RequestUUID, owner, o); e != nil {
		t.Fatal(e)
	}
	p.db.Exec("UPDATE merchants SET enabled=0 WHERE id=?", m.ID)
	w := portalCall(p, root+"/api/orders", "GET", nil, consumer)
	if !strings.Contains(w.Body.String(), "past-purchase") {
		t.Fatal("pause hid order history", w.Body.String())
	}
	w = portalCall(p, root+"/api/catalog", "GET", nil, consumer)
	if !strings.Contains(w.Body.String(), "暂未开放") {
		t.Fatal("pause still sells")
	}
	w = portalCall(p, root+"/api/orders", "GET", nil, nil)
	if !strings.Contains(w.Body.String(), "请先登录") {
		t.Fatal("pause bypassed customer authorization")
	}
	w = portalCall(p, root+"/api/register", "POST", map[string]string{"login": "new.buyer", "name": "new", "password": "controlled-password-123"}, nil)
	if !strings.Contains(w.Body.String(), "暂未开放") {
		t.Fatal("pause allows new registration")
	}
}
