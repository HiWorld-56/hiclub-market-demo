package main

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	hi "github.com/HiWorld-56/hi-proto/go/hi"
	ai "github.com/HiWorld-56/hi-proto/go/hi/ai"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
)

func TestSupplierSwitchUnloadsOnlyOwnGoodsAcrossPagesAndResumesPartialFailure(t *testing.T) {
	a := appForTest(t)
	for _, p := range []SupplierProduct{{ID: "first", Provider: "a", Stall: "c"}, {ID: "last", Provider: "a", Stall: "c"}, {ID: "other-provider", Provider: "b", Stall: "c"}} {
		if e := a.store.put("products", p.ID, p.Provider, p); e != nil {
			t.Fatal(e)
		}
	}
	states := map[string]pb.ProductListingStatus{"first": pb.ProductListingStatus_PRODUCT_LISTING_STATUS_HIDDEN, "last": pb.ProductListingStatus_PRODUCT_LISTING_STATUS_LISTED}
	listing := func(id string) *pb.ProductListing {
		state, ok := states[id]
		if !ok {
			state = pb.ProductListingStatus_PRODUCT_LISTING_STATUS_LISTED
		}
		return &pb.ProductListing{Uuid: proto.String("listing-" + id), Product: &pb.Product{Id: proto.String(id)}, Stall: &hi.Entity{Did: "c"}, Status: state.Enum()}
	}
	fail := true
	pages, delisted := []int32{}, []string{}
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		if path == "agent/list" {
			if key != connectionTestKey {
				t.Fatal("new key not validated")
			}
			proto.Merge(out, &pb.ListAgentsResp{Agents: []*ai.AgentInfo{{Base: &hi.Entity{Did: "b", Type: proto.String("robot")}}}})
			return nil
		}
		if key != "supplier-key" {
			t.Fatal("unloading or order check used target credential")
		}
		switch path {
		case "product_trade/list", "product_delivery/list":
		case "product_market/list_my_listings":
			req := in.(*pb.ListProductsReq)
			if req.GetStall() != "c" {
				t.Fatal("wrong source robot")
			}
			page := req.Pagination.GetPage()
			pages = append(pages, page)
			resp := out.(*pb.ListProductListingsResp)
			resp.Total = proto.Int64(103)
			if page == 1 {
				resp.List = append(resp.List, listing("first"))
				for i := 1; i < 100; i++ {
					resp.List = append(resp.List, listing(fmt.Sprint("unmanaged-", i)))
				}
			} else if page == 2 {
				resp.List = []*pb.ProductListing{listing("other-provider"), listing("unmanaged-last"), listing("last")}
			} else {
				t.Fatal("unbounded pagination")
			}
		case "product_market/set_listing_status":
			req := in.(*pb.SetProductListingStatusReq)
			id := strings.TrimPrefix(req.GetUuid(), "listing-")
			if id != "first" && id != "last" {
				t.Fatal("another supplier's goods were unloaded", id)
			}
			if req.GetStatus() != pb.ProductListingStatus_PRODUCT_LISTING_STATUS_DELISTED {
				t.Fatal("not an unload")
			}
			if id == "last" && fail {
				return errors.New("controlled downstream timeout")
			}
			states[id] = req.GetStatus()
			delisted = append(delisted, id)
			proto.Merge(out, listing(id))
		default:
			t.Fatal(path)
		}
		return nil
	}}
	input := ConnectionInput{connectionTestKey, "b"}
	if e := a.saveConnection(context.Background(), "supplier:a", input); e == nil || !strings.Contains(e.Error(), "卸货未完成") {
		t.Fatal("partial failure hidden", e)
	}
	if a.operator("supplier:a").Stall != "c" {
		t.Fatal("connection changed before unloading finished")
	}
	if states["first"] != pb.ProductListingStatus_PRODUCT_LISTING_STATUS_DELISTED || states["last"] != pb.ProductListingStatus_PRODUCT_LISTING_STATUS_LISTED {
		t.Fatal("failed unload incorrectly relisted goods")
	}
	fail = false
	if e := a.saveConnection(context.Background(), "supplier:a", input); e != nil {
		t.Fatal(e)
	}
	if a.operator("supplier:a").Stall != "b" {
		t.Fatal("completed unload did not switch")
	}
	if fmt.Sprint(pages) != "[1 2 1 2]" || fmt.Sprint(delisted) != "[first last]" {
		t.Fatal("pagination or retry not idempotent", pages, delisted)
	}
	for _, id := range []string{"first", "last"} {
		p, e := a.ownedProduct("a", id)
		if e != nil || p.Stall != "c" {
			t.Fatal("unload deleted or moved inventory", id, e)
		}
	}
}

func TestSupplierSwitchRechecksOrdersAfterUnloading(t *testing.T) {
	a := appForTest(t)
	if e := a.store.put("products", "p", "a", SupplierProduct{ID: "p", Provider: "a", Stall: "c"}); e != nil {
		t.Fatal(e)
	}
	checks := 0
	unloaded := false
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		switch path {
		case "agent/list":
			proto.Merge(out, &pb.ListAgentsResp{Agents: []*ai.AgentInfo{{Base: &hi.Entity{Did: "b", Type: proto.String("robot")}}}})
		case "product_trade/list":
			checks++
			if checks == 2 {
				proto.Merge(out, &pb.ListProductPurchasesResp{Total: proto.Int64(1), List: []*pb.ProductPurchaseOrder{fixtureOrder()}})
			}
		case "product_delivery/list":
		case "product_market/list_my_listings":
			proto.Merge(out, &pb.ListProductListingsResp{Total: proto.Int64(1), List: []*pb.ProductListing{{Uuid: proto.String("listing-p"), Product: &pb.Product{Id: proto.String("p")}, Stall: &hi.Entity{Did: "c"}, Status: pb.ProductListingStatus_PRODUCT_LISTING_STATUS_LISTED.Enum()}}})
		case "product_market/set_listing_status":
			unloaded = true
			proto.Merge(out, &pb.ProductListing{Uuid: proto.String("listing-p"), Product: &pb.Product{Id: proto.String("p")}, Stall: &hi.Entity{Did: "c"}, Status: pb.ProductListingStatus_PRODUCT_LISTING_STATUS_DELISTED.Enum()})
		default:
			t.Fatal(path)
		}
		return nil
	}}
	if e := a.saveConnection(context.Background(), "supplier:a", ConnectionInput{connectionTestKey, "b"}); e == nil || !strings.Contains(e.Error(), "卸货期间") {
		t.Fatal("new order during unload ignored", e)
	}
	if !unloaded || checks != 2 || a.operator("supplier:a").Stall != "c" {
		t.Fatal("pending order lost original operator")
	}
}
