package main

import (
	"context"
	"encoding/json"
	hi "github.com/HiWorld-56/hi-proto/go/hi"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
	"strings"
	"sync"
	"testing"
)

func TestAuditDirectSaleDoesNotConfusePayeeWithReseller(t *testing.T) {
	a := appForTest(t)
	o := fixtureOrder()
	o.Buyer = &hi.Entity{Did: "consumer-A"}
	o.Channel = pb.ProductPurchaseChannel_PRODUCT_PURCHASE_CHANNEL_DIRECT.Enum()
	j := SupplierJob{ID: o.GetId(), Provider: "a", Order: encode(o), SupplyCents: 930}
	if e := a.supplierFiat("a", &j); e != nil {
		t.Fatal(e)
	}
	p, e := a.loadFiat("supplier:a", "supplier:a:"+j.ID+":supply-settlement")
	if e != nil || p.Reseller.GetDid() != "b" || p.Supplier.GetDid() != "c" || p.Payer.GetEntity().GetDid() != "c" || p.Payee.GetExternal().GetAccountId() == "" || p.Total.GetAmount() != "9.30" {
		t.Fatal(p, e)
	}
	changed := proto.Clone(p).(*pb.ProductFiatSettlement)
	changed.Payee = entityParty(&hi.Entity{Did: "wrong"})
	if e = a.recordFiat("supplier:a", "supply-settlement", changed); e == nil {
		t.Fatal("retry rewrote actual money destination")
	}
}
func TestAuditSelfSaleCancellationReversesOriginalSupplyOnce(t *testing.T) {
	a := appForTest(t)
	o := fixtureOrder()
	d := &pb.ProductDeliveryOrder{Id: proto.String("self"), Seller: o.Supplier, Supplier: o.Supplier, Source: &pb.TerminalOrderRef{OrderId: proto.String("terminal")}, Line: &pb.ProductDeliveryLine{Product: o.Line.Product, Quantity: proto.Int64(1)}, Status: pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_CANCELLED.Enum(), AttributionStatus: pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_RECORDED.Enum()}
	f := &pb.ProductFulfillment{Status: pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_FAILED.Enum()}
	j := SupplierJob{ID: "self", Provider: "a", DeliveryOrder: encode(d), Result: encode(f), Stopped: true, SupplyCents: 330}
	if e := a.store.put("supplier_jobs", j.ID, "a", j); e != nil {
		t.Fatal(e)
	}
	if e := a.supplierFiat("a", &j); e != nil {
		t.Fatal(e)
	}
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		if path != "product_delivery/get" || key != "supplier-key" {
			t.Fatal(key, path)
		}
		proto.Merge(out, d)
		return nil
	}}
	req := &pb.SupplierRequest{RequestId: proto.String("cancel-1"), Operation: &pb.SupplierRequest_GetDelivery{GetDelivery: &pb.ProductDeliveryQuery{Id: d.Id}}}
	for i := 0; i < 2; i++ {
		if _, e := a.callback(context.Background(), "a", req); e != nil {
			t.Fatal(e)
		}
	}
	// New supplier prices, quantities or config cannot change a reversal's frozen amount/parties.
	j.SupplyCents = 9999
	var wg sync.WaitGroup
	for i := 0; i < 12; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if e := a.reverseSupplierFiat("a", &j); e != nil {
				t.Error(e)
			}
		}()
	}
	wg.Wait()
	forward, e := a.loadFiat("supplier:a", "supplier:a:self:supply-settlement")
	if e != nil {
		t.Fatal(e)
	}
	reverse, e := a.loadFiat("supplier:a", "supplier:a:self:supply-reversal")
	if e != nil || reverse.GetOriginalId() != forward.GetId() || !proto.Equal(reverse.Total, forward.Total) || !proto.Equal(reverse.Payer, forward.Payee) || !proto.Equal(reverse.Payee, forward.Payer) || reverse.Reseller.GetDid() != "c" || reverse.Supplier.GetDid() != "c" {
		t.Fatal(reverse, e)
	}
	rows, e := a.store.list("fiat_entries", "supplier:a", 20, 0)
	if e != nil || len(rows) != 2 {
		t.Fatal(len(rows), e)
	}
}
func TestAuditLegacyDirectKeepsUnknownSellingSourceAndRawEvidence(t *testing.T) {
	a := appForTest(t)
	o := fixtureOrder()
	o.Reseller = nil
	o.Channel = pb.ProductPurchaseChannel_PRODUCT_PURCHASE_CHANNEL_DIRECT.Enum()
	o.Buyer = &hi.Entity{Did: "A"}
	j := SupplierJob{ID: "old-direct", Provider: "a", Order: encode(o), SupplyCents: 55}
	if e := a.store.put("supplier_jobs", j.ID, "a", j); e != nil {
		t.Fatal(e)
	}
	if e := a.store.fiat("supplier:a", j.ID, "supply-settlement", 55); e != nil {
		t.Fatal(e)
	}
	var raw []byte
	if e := a.store.db.QueryRow("SELECT payload FROM fiat_entries WHERE id=?", "supplier:a:old-direct:supply-settlement").Scan(&raw); e != nil {
		t.Fatal(e)
	}
	p, e := a.decodeFiat("supplier:a", raw)
	if e != nil || p.Reseller != nil || p.Supplier.GetDid() != "c" || p.GetAttributionStatus() != pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_UNKNOWN_LEGACY {
		t.Fatal(p, e)
	}
	if e = a.reverseSupplierFiat("a", &j); e != nil {
		t.Fatal(e)
	}
	reverse, e := a.loadFiat("supplier:a", "supplier:a:old-direct:supply-reversal")
	if e != nil || reverse.Reseller != nil || reverse.GetOriginalId() != p.GetId() {
		t.Fatal(reverse, e)
	}
	var after []byte
	_ = a.store.db.QueryRow("SELECT payload FROM fiat_entries WHERE id=?", p.GetId()).Scan(&after)
	if string(raw) != string(after) {
		t.Fatal("legacy evidence rewritten")
	}
	j.ID = "new-unknown"
	if e = a.supplierFiat("a", &j); e == nil {
		t.Fatal("new incomplete attribution accepted")
	}
}
func TestAuditRefundRequiresOriginalAndDoesNotExposeConsumerSession(t *testing.T) {
	a := appForTest(t)
	secret := "raw-session-that-must-not-appear"
	o := &RetailOrder{ID: "retail", Consumer: secret, UnitCents: 199, Quantity: 2, Settlement: encode(&pb.ProductFiatSettlement{Reseller: &hi.Entity{Did: "b"}, Supplier: &hi.Entity{Did: "c"}, Payer: a.consumerParty(secret), Payee: entityParty(&hi.Entity{Did: "b"})})}
	if e := a.retailFiat(o, "retail-refund"); e == nil {
		t.Fatal("refund without original receipt accepted")
	}
	if e := a.retailFiat(o, "retail-receipt"); e != nil {
		t.Fatal(e)
	}
	o.UnitCents = 99999
	if e := a.retailFiat(o, "retail-refund"); e != nil {
		t.Fatal(e)
	}
	p, e := a.loadFiat("retail", "retail:retail:retail-refund")
	b, _ := json.Marshal(wire(p))
	if e != nil || p.Total.GetAmount() != "3.98" || strings.Contains(string(b), secret) || p.Payer.GetEntity().GetDid() != "b" || p.Payee.GetExternal() == nil {
		t.Fatal(p, e)
	}
}
