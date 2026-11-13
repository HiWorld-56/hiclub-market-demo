package main

import (
	"context"
	"encoding/json"
	"errors"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
	"testing"
)

func TestOwnCheckoutRetriesOriginalFulfillmentWithoutPurchaseOrSelfPayment(t *testing.T) {
	a := appForTest(t)
	a.connections = nil
	a.cfg.Retail = a.cfg.Suppliers["a"]
	listing := fixtureListing()
	listing.Product.Info.Pricing.CnyAmount = proto.String("1.99")
	var req *pb.SubmitProductDeliveryReq
	attempts := 0
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		if key != "supplier-key" {
			t.Fatal("credential changed")
		}
		switch path {
		case "product_market_directory/get_listing":
			if in.(*pb.GetProductListingReq).GetSellingStall() != "c" {
				t.Fatal("missing stall scope")
			}
			proto.Merge(out, listing)
		case "product_delivery/submit":
			attempts++
			current := in.(*pb.SubmitProductDeliveryReq)
			if req == nil {
				req = proto.Clone(current).(*pb.SubmitProductDeliveryReq)
				return errors.New("reply lost")
			}
			if !proto.Equal(req, current) {
				t.Fatal("retry changed fulfillment input")
			}
			proto.Merge(out, &pb.ProductDeliveryOrder{Id: proto.String("own-order"), Seller: listing.Stall, Source: req.Source, Line: &pb.ProductDeliveryLine{Product: listing.Product, Quantity: proto.Int64(2)}, Target: req.Target, Status: pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_FULFILLMENT.Enum()})
		default:
			t.Fatal("own order attempted purchase/payment", path)
		}
		return nil
	}}
	input := Checkout{newID(), "p", 2, json.RawMessage(`{"digital":{"email":"customer@example.com"}}`)}
	first, e := a.checkout(context.Background(), "customer", input)
	if e != nil || first.LastError == "" || !first.RetailPaid {
		t.Fatal(first, e)
	}
	restarted := &App{cfg: a.cfg, market: a.market, store: a.store}
	second, e := restarted.checkout(context.Background(), "customer", input)
	if e != nil || len(second.Delivery) == 0 || len(second.Group) > 0 || second.ID != first.ID {
		t.Fatal(second, e)
	}
	if _, e = restarted.checkout(context.Background(), "customer", input); e != nil || attempts != 2 {
		t.Fatal(attempts, e)
	}
	entries, e := a.store.list("fiat_entries", "retail", 20, 0)
	if e != nil || len(entries) != 1 {
		t.Fatal(len(entries), e)
	}
	input.Quantity = 3
	if _, e = restarted.checkout(context.Background(), "customer", input); e == nil {
		t.Fatal("idempotency conflict accepted")
	}
}
func TestOwnSupplierCallbackAndDeliveryUseOwnOrderAndStableResult(t *testing.T) {
	a := appForTest(t)
	purchase := fixtureOrder()
	order := &pb.ProductDeliveryOrder{Id: proto.String("own"), Seller: purchase.Supplier, Source: &pb.TerminalOrderRef{OrderId: proto.String("retail")}, Line: &pb.ProductDeliveryLine{Product: purchase.Line.Product, Quantity: proto.Int64(1), Fulfillment: purchase.Line.Fulfillment}, Target: purchase.Target, Status: pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_FULFILLMENT.Enum()}
	if e := a.store.put("products", "p", "a", SupplierProduct{ID: "p", Provider: "a", SupplyCents: 30}); e != nil {
		t.Fatal(e)
	}
	reports := 0
	var first []byte
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		switch path {
		case "product_delivery/get":
			proto.Merge(out, order)
		case "product_delivery/report_fulfillment":
			reports++
			if reports == 1 {
				first = encode(in)
				return errors.New("timeout")
			}
			if string(first) != string(encode(in)) {
				t.Fatal("new delivery on retry")
			}
		default:
			t.Fatal("unexpected purchase/payment call", path)
		}
		return nil
	}}
	req := &pb.SupplierRequest{RequestId: proto.String("request"), Operation: &pb.SupplierRequest_FulfillDelivery{FulfillDelivery: order}}
	if _, e := a.callback(context.Background(), "a", req); e != nil {
		t.Fatal(e)
	}
	if e := a.deliver(context.Background(), "a", "own", "digital"); e == nil {
		t.Fatal("expected report timeout")
	}
	if e := a.deliver(context.Background(), "a", "own", "retry"); e != nil || reports != 2 {
		t.Fatal(e, reports)
	}
	if _, e := a.callback(context.Background(), "b", req); e == nil {
		t.Fatal("cross-provider job exposed")
	}
}
