package main

import (
	"context"
	"errors"
	hi "github.com/HiWorld-56/hi-proto/go/hi"
	ai "github.com/HiWorld-56/hi-proto/go/hi/ai"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
	"testing"
)

func stallSwitchMarket(t *testing.T, a *App, blocked bool) {
	t.Helper()
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		switch path {
		case "agent/list":
			if key != connectionTestKey {
				return errors.New("invalid new user key")
			}
			if in.(*ai.ListAgentsReq).Agents[0] != "b" {
				return errors.New("unexpected target")
			}
			proto.Merge(out, &pb.ListAgentsResp{Agents: []*ai.AgentInfo{{Base: &hi.Entity{Did: "b", Type: proto.String("robot"), Name: proto.String("new robot"), Update: proto.Int64(123)}}}})
		case "product_trade/list":
			if key != "supplier-key" || in.(*pb.ListProductPurchasesReq).GetStall() != "c" {
				t.Fatal("order guard used the new credential")
			}
			if blocked {
				proto.Merge(out, &pb.ListProductPurchasesResp{List: []*pb.ProductPurchaseOrder{fixtureOrder()}, Total: proto.Int64(1)})
			}
		case "product_delivery/list":
			if key != "supplier-key" || in.(*pb.ProductStallQuery).GetStall() != "c" {
				t.Fatal("delivery guard used the new credential")
			}
		case "product_market/list_my_listings":
			if key != "supplier-key" || in.(*pb.ListProductsReq).GetStall() != "c" {
				t.Fatal("unloading used the new connection")
			}
		case "product_inventory/get":
			if key != "supplier-key" {
				t.Fatal("old product callback used new key")
			}
			proto.Merge(out, &pb.ProductInventoryItem{Product: &pb.Product{Id: proto.String("p")}, Stall: &hi.Entity{Did: "c"}})
		default:
			return errors.New("unexpected market operation " + path)
		}
		return nil
	}}
}
func TestSupplierSwitchWithGoodsPreservesOriginalStallAndCallbacks(t *testing.T) {
	a := appForTest(t)
	stallSwitchMarket(t, a, false)
	detail := &pb.ProductDetail{ProductId: proto.String("p"), Version: proto.String("1")}
	if e := a.store.put("products", "p", "a", SupplierProduct{ID: "p", Provider: "a", Stall: "c", Detail: encode(detail)}); e != nil {
		t.Fatal(e)
	}
	a.connections["supplier:a"] = MarketConnection{Role: "supplier:a", APIKey: "supplier-key", Stall: &hi.Entity{Did: "c", Type: proto.String("robot"), Name: proto.String("old robot"), Update: proto.Int64(12)}}
	if e := a.saveConnection(context.Background(), "supplier:a", ConnectionInput{connectionTestKey, "b"}); e != nil {
		t.Fatal(e)
	}
	if a.operator("supplier:a").Stall != "b" {
		t.Fatal("new stall was not saved")
	}
	old, e := a.supplierOperator("a", "c")
	if e != nil || old.APIKey != "supplier-key" {
		t.Fatal("original connection lost", e)
	}
	rows, e := a.store.supplierRows("products", "a", "b", 20, 0)
	if e != nil || len(rows) != 0 {
		t.Fatal("old goods assigned to new robot", e)
	}
	rows, e = a.store.supplierRows("products", "a", "c", 20, 0)
	if e != nil || len(rows) != 1 {
		t.Fatal("old goods removed", e)
	}
	if _, e = a.supplierDetail("a", "p"); e != nil {
		t.Fatal("old detail stopped", e)
	}
	if _, e = a.callback(context.Background(), "a", &pb.SupplierRequest{RequestId: proto.String("register"), Operation: &pb.SupplierRequest_ProductRegistered{ProductRegistered: &pb.Product{Id: proto.String("p")}}}); e != nil {
		t.Fatal("original callback stopped", e)
	}
	restarted := &App{cfg: a.cfg, store: a.store, market: a.market}
	if e = restarted.loadConnections(); e != nil {
		t.Fatal(e)
	}
	restored, e := restarted.supplierOperator("a", "c")
	if e != nil || restored.APIKey != "supplier-key" {
		t.Fatal("archived connection lost on restart", e)
	}
}
func TestSupplierSwitchBlocksMarketOrderBeforeCallback(t *testing.T) {
	a := appForTest(t)
	stallSwitchMarket(t, a, true)
	if e := a.saveConnection(context.Background(), "supplier:a", ConnectionInput{connectionTestKey, "b"}); e == nil {
		t.Fatal("open market order accepted")
	}
	if a.operator("supplier:a").Stall != "c" || a.operator("supplier:a").APIKey != "supplier-key" {
		t.Fatal("rejected switch changed old connection")
	}
}
func TestSupplierSwitchOrderPaginationAndTerminalStates(t *testing.T) {
	a := appForTest(t)
	pages := 0
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		switch path {
		case "product_trade/list":
			page := in.(*pb.ListProductPurchasesReq).Pagination.GetPage()
			pages++
			resp := out.(*pb.ListProductPurchasesResp)
			resp.Total = proto.Int64(21)
			if page == 1 {
				for i := 0; i < 20; i++ {
					resp.List = append(resp.List, &pb.ProductPurchaseOrder{Status: pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_COMPLETE.Enum()})
				}
			}
			if page == 2 {
				resp.List = append(resp.List, &pb.ProductPurchaseOrder{Status: pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUND_PAYMENT.Enum()})
			}
		default:
			t.Fatal("unexpected query", path)
		}
		return nil
	}}
	open, e := a.supplierHasOpenOrders(context.Background(), a.operator("supplier:a"))
	if e != nil || !open || pages != 2 {
		t.Fatal("missed later-page refund", e, pages)
	}
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		switch path {
		case "product_trade/list":
			proto.Merge(out, &pb.ListProductPurchasesResp{Total: proto.Int64(3), List: []*pb.ProductPurchaseOrder{{Status: pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_COMPLETE.Enum()}, {Status: pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_CANCELLED.Enum()}, {Status: pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUNDED.Enum()}}})
		case "product_delivery/list":
			proto.Merge(out, &pb.ListProductDeliveriesResp{Total: proto.Int64(2), List: []*pb.ProductDeliveryOrder{{Status: pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_COMPLETE.Enum()}, {Status: pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_CANCELLED.Enum()}}})
		default:
			t.Fatal(path)
		}
		return nil
	}}
	open, e = a.supplierHasOpenOrders(context.Background(), a.operator("supplier:a"))
	if e != nil || open {
		t.Fatal("terminal history blocked switch", e)
	}
	a.market = fakeMarket{func(string, string, proto.Message, proto.Message) error { return errors.New("authorization expired") }}
	if _, e = a.supplierHasOpenOrders(context.Background(), a.operator("supplier:a")); e == nil {
		t.Fatal("unknown order state treated as idle")
	}
}
func TestSupplierProductOwnershipMigrationUsesUploadReceipt(t *testing.T) {
	a := appForTest(t)
	p := SupplierProduct{ID: "p", Provider: "a", SupplyCents: 30}
	if e := a.store.put("products", "p", "a", p); e != nil {
		t.Fatal(e)
	}
	resp := &pb.ListProductInventoryResp{List: []*pb.ProductInventoryItem{{Product: &pb.Product{Id: proto.String("p")}, Stall: &hi.Entity{Did: "c", Update: proto.Int64(42)}}}}
	if e := a.store.put("operations", "upload:a:old", "a", Operation{Response: encode(resp)}); e != nil {
		t.Fatal(e)
	}
	if e := a.migrateSupplierStalls(); e != nil {
		t.Fatal(e)
	}
	if e := a.store.get("products", "p", &p); e != nil || p.Stall != "c" || p.SupplyCents != 30 {
		t.Fatal("migration lost original ownership", e)
	}
	if e := a.store.put("products", "unknown", "a", SupplierProduct{ID: "unknown", Provider: "a"}); e != nil {
		t.Fatal(e)
	}
	if e := a.migrateSupplierStalls(); e == nil {
		t.Fatal("unknown ownership silently assigned to current selection")
	}
}

func TestSupplierSwitchDirectDeliveryReviewBlocksAndKeyRotationAllowed(t *testing.T) {
	a := appForTest(t)
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		switch path {
		case "product_trade/list":
		case "product_delivery/list":
			proto.Merge(out, &pb.ListProductDeliveriesResp{Total: proto.Int64(1), List: []*pb.ProductDeliveryOrder{{Status: pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_REVIEW.Enum()}}})
		default:
			t.Fatal(path)
		}
		return nil
	}}
	open, e := a.supplierHasOpenOrders(context.Background(), a.operator("supplier:a"))
	if e != nil || !open {
		t.Fatal("review order did not block", e)
	}
	connectionMarket(t, a)
	if e = a.saveConnection(context.Background(), "supplier:a", ConnectionInput{connectionTestKey, "c"}); e != nil {
		t.Fatal("same robot key rotation queried blocked orders", e)
	}
}

func TestSupplierSwitchKeepsInFlightCallbacksOnOriginalStallAndSettlement(t *testing.T) {
	for _, direct := range []bool{false, true} {
		t.Run(map[bool]string{false: "purchase", true: "direct"}[direct], func(t *testing.T) {
			a := appForTest(t)
			stallSwitchMarket(t, a, false)
			if e := a.store.put("products", "p", "a", SupplierProduct{ID: "p", Provider: "a", Stall: "c", SupplyCents: 30}); e != nil {
				t.Fatal(e)
			}
			if e := a.saveConnection(context.Background(), "supplier:a", ConnectionInput{connectionTestKey, "b"}); e != nil {
				t.Fatal(e)
			}
			purchase := fixtureOrder()
			delivery := &pb.ProductDeliveryOrder{Id: proto.String("own"), Seller: purchase.Supplier, Supplier: purchase.Supplier, AttributionStatus: pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_RECORDED.Enum(), Source: &pb.TerminalOrderRef{OrderId: proto.String("retail")}, Line: &pb.ProductDeliveryLine{Product: purchase.Line.Product, Quantity: proto.Int64(1), Fulfillment: purchase.Line.Fulfillment}, Target: purchase.Target, Status: pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_FULFILLMENT.Enum()}
			reports := 0
			a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
				if key != "supplier-key" {
					t.Fatal("old goods used new connection", path)
				}
				switch path {
				case "product_trade/get":
					proto.Merge(out, purchase)
				case "product_delivery/get":
					proto.Merge(out, delivery)
				case "product_trade/report_fulfillment", "product_delivery/report_fulfillment":
					reports++
				default:
					t.Fatal(path)
				}
				return nil
			}}
			req := &pb.SupplierRequest{RequestId: proto.String("old-goods-new-order"), Operation: &pb.SupplierRequest_FulfillOrder{FulfillOrder: purchase}}
			id := purchase.GetId()
			if direct {
				req.Operation = &pb.SupplierRequest_FulfillDelivery{FulfillDelivery: delivery}
				id = delivery.GetId()
			}
			if _, e := a.callback(context.Background(), "a", req); e != nil {
				t.Fatal("old goods callback failed", e)
			}
			var j SupplierJob
			if e := a.store.get("supplier_jobs", id, &j); e != nil || j.Stall != "c" {
				t.Fatal("order moved to new stall", e)
			}
			if e := a.deliver(context.Background(), "a", id, "digital"); e != nil {
				t.Fatal("original order delivery failed", e)
			}
			if reports != 1 {
				t.Fatal("missing delivery report", reports)
			}
			record, e := a.loadFiat("supplier:a", "supplier:a:"+id+":supply-settlement")
			if e != nil || record.Supplier.GetDid() != "c" {
				t.Fatal("original settlement lost stall", e)
			}
		})
	}
}
