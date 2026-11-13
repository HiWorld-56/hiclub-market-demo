package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	hi "github.com/HiWorld-56/hi-proto/go/hi"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	did "github.com/HiWorld-56/hi-proto/go/hi/did"
	"google.golang.org/protobuf/proto"
)

type fakeMarket struct {
	fn func(string, string, proto.Message, proto.Message) error
}

func (f fakeMarket) Call(_ context.Context, key, path string, in, out proto.Message) error {
	return f.fn(key, path, in, out)
}
func appForTest(t *testing.T) *App {
	t.Helper()
	s, e := openStore(filepath.Join(t.TempDir(), "demo.db"))
	if e != nil {
		t.Fatal(e)
	}
	t.Cleanup(func() { s.db.Close() })
	return &App{store: s, connections: map[string]MarketConnection{"retail": {Role: "retail", APIKey: "retail-key", Stall: &hi.Entity{Did: "b", Name: proto.String("销售B"), Type: proto.String("robot")}}}, cfg: Config{PublicURL: "https://product-supplier.hi.lan/demo", Retail: Operator{Stall: "b", APIKey: "retail-key"}, Suppliers: map[string]Operator{"a": {Stall: "c", APIKey: "supplier-key", CallbackToken: "callback-a"}, "b": {Stall: "c", APIKey: "supplier-b-key", CallbackToken: "callback-b"}}}}
}
func fixtureListing() *pb.ProductListing {
	return &pb.ProductListing{
		Product: &pb.Product{Id: proto.String("p"), Info: &pb.ProductInfo{Name: proto.String("数字商品"), Pricing: &pb.ProductPricing{Digital: &did.CoinAmount{Coin: &did.Coin{Name: proto.String("APT")}, Amount: proto.String("0.000001")}}}},
		Stall:   &hi.Entity{Did: "c"}, AvailableQuantity: proto.Int64(10), Purchasable: proto.Bool(true),
		Fulfillment: &pb.ProductFulfillmentSpec{Type: pb.ProductDeliveryType_PRODUCT_DELIVERY_TYPE_DIGITAL.Enum()},
	}
}
func fixtureOrder() *pb.ProductPurchaseOrder {
	l := fixtureListing()
	return &pb.ProductPurchaseOrder{Id: proto.String("purchase"), Buyer: &hi.Entity{Did: "b"}, Reseller: &hi.Entity{Did: "b"}, AttributionStatus: pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_RECORDED.Enum(), Channel: pb.ProductPurchaseChannel_PRODUCT_PURCHASE_CHANNEL_DISTRIBUTION.Enum(), Supplier: &hi.Entity{Did: "c"}, Line: &pb.ProductPurchaseLine{Product: l.Product, Quantity: proto.Int64(1), Total: l.Product.Info.Pricing.Digital, Fulfillment: l.Fulfillment},
		Target: &pb.ProductDeliveryTarget{Recipient: &pb.ProductDeliveryTarget_Digital{Digital: &pb.DigitalRecipient{Email: proto.String("demo@example.com")}}},
		Status: pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_FULFILLMENT.Enum(), Payment: &pb.SettlementPayment{Status: pb.SettlementPaymentStatus_SETTLEMENT_PAYMENT_STATUS_PAID.Enum(), TxHash: proto.String("real-hash")},
	}
}
func TestCheckoutRetryAfterTimeoutAndRestart(t *testing.T) {
	a := appForTest(t)
	ctx := context.Background()
	if e := a.store.put("catalog", "p", "retail", CatalogItem{"p", 199, true}); e != nil {
		t.Fatal(e)
	}
	attempts := 0
	var original []byte
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		if key != "retail-key" {
			t.Fatal("wrong credential")
		}
		switch path {
		case "product_market_directory/get_listing":
			proto.Merge(out, fixtureListing())
		case "product_trade/submit":
			attempts++
			if attempts == 1 {
				original = encode(in)
				return errors.New("timeout")
			}
			if !proto.Equal(in, mustSubmission(t, original)) {
				t.Fatal("retry changed purchase")
			}
			proto.Merge(out, &pb.ProductPurchaseGroup{Orders: []*pb.ProductPurchaseOrder{fixtureOrder()}})
		default:
			t.Fatal(path)
		}
		return nil
	}}
	in := Checkout{newID(), "p", 2, json.RawMessage(`{"digital":{"email":"demo@example.com"}}`)}
	o, e := a.checkout(ctx, "consumer-1", in)
	if e != nil || o.LastError == "" || !o.RetailPaid {
		t.Fatal(o, e)
	}
	// Recreate the service around persisted storage, not just an in-memory retry.
	restarted := &App{store: a.store, cfg: a.cfg, market: a.market}
	retry, e := restarted.checkout(ctx, "consumer-1", in)
	if e != nil || retry.ID != o.ID || len(retry.Group) == 0 {
		t.Fatal(retry, e)
	}
	if _, e = restarted.checkout(ctx, "consumer-1", in); e != nil || attempts != 2 {
		t.Fatal(attempts, e)
	}
	rows, e := a.store.list("fiat_entries", "retail", 20, 0)
	if e != nil || len(rows) != 1 {
		t.Fatal(len(rows), e)
	}
	f, e := a.decodeFiat("retail", rows[0])
	if e != nil || f.Total.GetAmount() != "3.98" || !f.GetSimulated() {
		t.Fatal(f)
	}
	in.Quantity = 3
	if _, e = a.checkout(ctx, "consumer-1", in); e == nil {
		t.Fatal("conflicting input accepted")
	}
}
func mustSubmission(t *testing.T, b []byte) *pb.TerminalOrderSubmission {
	t.Helper()
	p := &pb.TerminalOrderSubmission{}
	if e := decode(b, p); e != nil {
		t.Fatal(e)
	}
	return p
}
func TestConcurrentSimulatedLedgerIdempotence(t *testing.T) {
	a := appForTest(t)
	var wg sync.WaitGroup
	for range 20 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e := a.store.fiat("retail", "o", "retail-receipt", 199); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	rows, e := a.store.list("fiat_entries", "retail", 20, 0)
	if e != nil || len(rows) != 1 {
		t.Fatal(len(rows), e)
	}
	if e = a.store.fiat("retail", "o", "retail-receipt", 200); e == nil {
		t.Fatal("conflicting ledger accepted")
	}
}
func TestSupplierCallbackVerifiesPaymentAndIsolation(t *testing.T) {
	a := appForTest(t)
	o := fixtureOrder()
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		if key != "supplier-key" || path != "product_trade/get" {
			t.Fatal(key, path)
		}
		proto.Merge(out, o)
		return nil
	}}
	if e := a.store.put("products", "p", "a", SupplierProduct{ID: "p", Provider: "a", SupplyCents: 30}); e != nil {
		t.Fatal(e)
	}
	req := &pb.SupplierRequest{RequestId: proto.String("request-1"), Operation: &pb.SupplierRequest_FulfillOrder{FulfillOrder: o}}
	unpaid := proto.Clone(o).(*pb.ProductPurchaseOrder)
	unpaid.Payment.Status = pb.SettlementPaymentStatus_SETTLEMENT_PAYMENT_STATUS_PENDING.Enum()
	o = unpaid
	if _, e := a.callback(context.Background(), "a", req); e == nil {
		t.Fatal("accepted unpaid order")
	}
	o = fixtureOrder()
	first, e := a.callback(context.Background(), "a", req)
	if e != nil {
		t.Fatal(e)
	}
	second, e := a.callback(context.Background(), "a", req)
	if e != nil || !proto.Equal(first, second) {
		t.Fatal(e)
	}
	req.RequestId = proto.String("query-2")
	req.Operation = &pb.SupplierRequest_GetFulfillment{GetFulfillment: &pb.ProductPurchaseQuery{Id: o.Id}}
	if _, e = a.callback(context.Background(), "b", req); e == nil {
		t.Fatal("cross supplier job exposed")
	}
	entries, e := a.store.list("fiat_entries", "supplier:a", 20, 0)
	if e != nil || len(entries) != 1 {
		t.Fatal(e, len(entries))
	}
}
func TestDigitalDeliveryPersistsBeforeFailedReport(t *testing.T) {
	a := appForTest(t)
	o := fixtureOrder()
	reports := 0
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		switch path {
		case "product_trade/get":
			proto.Merge(out, o)
		case "product_trade/report_fulfillment":
			reports++
			if reports == 1 {
				return errors.New("report timeout")
			}
			proto.Merge(out, o)
		default:
			t.Fatal(path)
		}
		return nil
	}}
	accepted := &pb.ProductFulfillment{Status: pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_ACCEPTED.Enum(), Revision: proto.Int64(1), EventId: proto.String("accepted")}
	j := SupplierJob{ID: o.GetId(), Provider: "a", Order: encode(o), Result: encode(accepted), SupplyCents: 30}
	if e := a.store.put("supplier_jobs", j.ID, "a", j); e != nil {
		t.Fatal(e)
	}
	if e := a.deliver(context.Background(), "a", j.ID, "digital"); e == nil {
		t.Fatal("expected report failure")
	}
	var first SupplierJob
	if e := a.store.get("supplier_jobs", j.ID, &first); e != nil {
		t.Fatal(e)
	}
	if first.Artifact == "" || first.DeliveryToken == "" || first.LastError == "" {
		t.Fatal("delivery not saved")
	}
	if e := a.deliver(context.Background(), "a", j.ID, "digital"); e != nil {
		t.Fatal(e)
	}
	var second SupplierJob
	if e := a.store.get("supplier_jobs", j.ID, &second); e != nil {
		t.Fatal(e)
	}
	if first.Artifact != second.Artifact || first.DeliveryToken != second.DeliveryToken || string(first.Result) != string(second.Result) {
		t.Fatal("duplicate delivery generated")
	}
}
func TestRetailRefundRequiresActualMarketRefund(t *testing.T) {
	a := appForTest(t)
	o := fixtureOrder()
	g := &pb.ProductPurchaseGroup{Orders: []*pb.ProductPurchaseOrder{o}}
	local := RetailOrder{ID: "retail-1", Consumer: "consumer-1", RequestUUID: newID(), Quantity: 1, UnitCents: 199, RefundRequested: true, Group: encode(g)}
	if e := a.store.put("retail_orders", "consumer-1:"+local.RequestUUID, "consumer-1", local); e != nil {
		t.Fatal(e)
	}
	if e := a.retailFiat(&local, "retail-receipt"); e != nil {
		t.Fatal(e)
	}
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error { proto.Merge(out, o); return nil }}
	if e := a.finishRetailRefund(context.Background(), local.ID); e == nil {
		t.Fatal("refunded before chain result")
	}
	o.Status = pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUNDED.Enum()
	if e := a.finishRetailRefund(context.Background(), local.ID); e != nil {
		t.Fatal(e)
	}
	if e := a.finishRetailRefund(context.Background(), local.ID); e != nil {
		t.Fatal(e)
	}
	entries, _ := a.store.list("fiat_entries", "retail", 20, 0)
	if len(entries) != 2 {
		t.Fatal("expected original receipt plus one idempotent refund")
	}
}
func TestConsumerAndSupplierPermissions(t *testing.T) {
	a := appForTest(t)
	r := httptest.NewRequest("GET", "/demo/api/supplier/a/products", nil)
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "请先登录") {
		t.Fatal(w.Code, w.Body)
	}
	token := "supplier-b-session"
	if e := a.store.put("sessions", fingerprint([]byte(token)), "supplier:b", Session{"supplier:b", time.Now().Add(time.Hour).Unix()}); e != nil {
		t.Fatal(e)
	}
	r = httptest.NewRequest("GET", "/demo/api/supplier/a/products", nil)
	r.AddCookie(&http.Cookie{Name: cookieName("supplier:a"), Value: token})
	w = httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if !strings.Contains(w.Body.String(), "会话已过期") {
		t.Fatal(w.Body)
	}
	row := RetailOrder{ID: "private", Consumer: "one", RequestUUID: "uuid"}
	if e := a.store.put("retail_orders", "one:uuid", "one", row); e != nil {
		t.Fatal(e)
	}
	if _, _, e := a.findRetail("private", "two"); e == nil {
		t.Fatal("other consumer read order")
	}
}
func TestCallbackStrictBodyAndNoCookieDependency(t *testing.T) {
	a := appForTest(t)
	detail := &pb.ProductDetail{ProductId: proto.String("p"), Version: proto.String("1"), Sections: []*pb.ProductDetailSection{{Content: &pb.ProductDetailSection_Text{Text: "详情"}}}}
	if e := a.store.put("products", "p", "a", SupplierProduct{ID: "p", Provider: "a", Detail: encode(detail)}); e != nil {
		t.Fatal(e)
	}
	for _, tc := range []struct {
		body, token string
		ok          bool
	}{
		{`{"id":"p"}`, "callback-a", true},
		{`{"id":"p","customId":"x"}`, "callback-a", false},
		{`{"id":"p"}`, "callback-b", false},
	} {
		r := httptest.NewRequest("POST", "/demo/callback/a/detail", strings.NewReader(tc.body))
		r.Header.Set("Authorization", "Bearer "+tc.token)
		w := httptest.NewRecorder()
		a.ServeHTTP(w, r)
		if (w.Code == 200) != tc.ok {
			t.Fatal(tc, w.Code, w.Body)
		}
	}
}
func TestFindRetailBeyondFirstPage(t *testing.T) {
	a := appForTest(t)
	for i := range 110 {
		o := RetailOrder{ID: newID(), RequestUUID: newID(), Consumer: "one"}
		if i == 0 {
			o.ID = "oldest"
		}
		if e := a.store.put("retail_orders", "one:"+o.RequestUUID, "one", o); e != nil {
			t.Fatal(e)
		}
	}
	if _, _, e := a.findRetail("oldest", "one"); e != nil {
		t.Fatal(e)
	}
}
func TestNoSilentFalseStockPresence(t *testing.T) {
	l := fixtureListing()
	l.AvailableQuantity = nil
	a := appForTest(t)
	_ = a.store.put("catalog", "p", "retail", CatalogItem{"p", 100, true})
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error { proto.Merge(out, l); return nil }}
	if _, e := a.checkout(context.Background(), "consumer", Checkout{newID(), "p", 1, json.RawMessage(`{"digital":{"email":"demo@example.com"}}`)}); e == nil {
		t.Fatal("unconfigured stock treated as buyable")
	}
	var count int
	if e := a.store.db.QueryRow("SELECT count(*) FROM fiat_entries").Scan(&count); e != nil || count != 0 {
		t.Fatal(count, e)
	}
}
func TestConsumerViewDoesNotExposeProcurementPrice(t *testing.T) {
	a := appForTest(t)
	o := fixtureOrder()
	g := &pb.ProductPurchaseGroup{Orders: []*pb.ProductPurchaseOrder{o}}
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error { proto.Merge(out, o); return nil }}
	out, e := a.retailView(context.Background(), RetailOrder{ID: "one", Group: encode(g), UnitCents: 199, Quantity: 1}, false)
	if e != nil {
		t.Fatal(e)
	}
	b, _ := json.Marshal(out)
	if strings.Contains(string(b), "real-hash") || strings.Contains(string(b), "0.000001") || strings.Contains(string(b), "retail-key") {
		t.Fatal(string(b))
	}
}
func TestNoRefundForDeliveredJob(t *testing.T) {
	a := appForTest(t)
	o := fixtureOrder()
	o.Status = pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUND_REQUESTED.Enum()
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		if path != "product_trade/get" {
			t.Fatal("should never approve refund")
		}
		proto.Merge(out, o)
		return nil
	}}
	f := &pb.ProductFulfillment{Status: pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_COMPLETE.Enum()}
	if e := a.store.put("supplier_jobs", o.GetId(), "a", SupplierJob{ID: o.GetId(), Provider: "a", Result: encode(f)}); e != nil {
		t.Fatal(e)
	}
	if e := a.deliver(context.Background(), "a", o.GetId(), "refund"); e == nil {
		t.Fatal("delivered job refunded as unshipped")
	}
}
func TestStorageMissingIsNotFakeSuccess(t *testing.T) {
	a := appForTest(t)
	var row RetailOrder
	if e := a.store.get("retail_orders", "missing", &row); !errors.Is(e, sql.ErrNoRows) {
		t.Fatal(e)
	}
}

func TestLogoutRevokesOnlyCurrentRole(t *testing.T) {
	a := appForTest(t)
	token := "test-role-token"
	id := fingerprint([]byte(token))
	if e := a.store.put("sessions", id, "retail", Session{"retail", time.Now().Add(time.Hour).Unix()}); e != nil {
		t.Fatal(e)
	}
	r := httptest.NewRequest("POST", "/demo/api/logout", strings.NewReader(`{"role":"retail"}`))
	r.AddCookie(&http.Cookie{Name: cookieName("retail"), Value: token})
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 200 {
		t.Fatal(w.Body)
	}
	var s Session
	if e := a.store.get("sessions", id, &s); !errors.Is(e, sql.ErrNoRows) {
		t.Fatal("session still valid", e)
	}
	if _, e := a.session(r, "retail"); e == nil {
		t.Fatal("revoked token accepted")
	}
}
func TestExistingCoinEndpointUsesGet(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" || r.URL.Path != "/api/v1/base/list_coins" {
			t.Error("wrong existing HTTP route", r.Method, r.URL.Path)
		}
		_, _ = w.Write([]byte(`{"code":0,"data":{"list":[]}}`))
	}))
	defer srv.Close()
	m := &HTTPMarket{base: srv.URL, http: srv.Client()}
	if e := m.Call(context.Background(), "", "base/list_coins", &hi.Pagination{}, &did.ListCoinsResp{}); e != nil {
		t.Fatal(e)
	}
}
func TestRejectedSubmissionCanRefundButUnknownCannot(t *testing.T) {
	for _, definite := range []bool{false, true} {
		a := appForTest(t)
		o := RetailOrder{ID: newID(), Consumer: "one", RequestUUID: newID(), UnitCents: 199, Quantity: 1, RefundRequested: true, SubmissionRejected: definite}
		if e := a.store.put("retail_orders", "one:"+o.RequestUUID, "one", o); e != nil {
			t.Fatal(e)
		}
		o.Settlement = encode(&pb.ProductFiatSettlement{Reseller: &hi.Entity{Did: "b"}, Supplier: &hi.Entity{Did: "c"}, Payer: a.consumerParty(o.Consumer), Payee: entityParty(&hi.Entity{Did: "b"})})
		if e := a.retailFiat(&o, "retail-receipt"); e != nil {
			t.Fatal(e)
		}
		e := a.finishRetailRefund(context.Background(), o.ID)
		if (e == nil) != definite {
			t.Fatal(definite, e)
		}
	}
}
