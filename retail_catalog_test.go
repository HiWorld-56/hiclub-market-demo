package main

import (
	"encoding/json"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
	"net/http/httptest"
	"testing"
)

func TestRetailSellableUsesRobotDirectoryAndPreservesListings(t *testing.T) {
	a := appForTest(t)
	// This robot supplies and sells: there is no exclusive supplier/reseller type.
	a.connections = nil
	a.cfg.Retail = a.cfg.Suppliers["a"]
	called := 0
	own := fixtureListing()
	own.Product.Id = proto.String("own-listed")
	joined := proto.Clone(own).(*pb.ProductListing)
	joined.Product.Id = proto.String("joined-listed")
	joined.Stall.Did = "another-supplier"
	a.market = fakeMarket{func(key, path string, in, out proto.Message) error {
		called++
		if key != "supplier-key" || path != "product_market_directory/list_sellable_listings" {
			t.Fatal(key, path)
		}
		req := in.(*pb.ListProductsReq)
		if req.GetStall() != "c" || req.Pagination.GetPage() != 2 || req.Pagination.GetLimit() != 20 {
			t.Fatal(req)
		}
		proto.Merge(out, &pb.ListProductListingsResp{List: []*pb.ProductListing{own, joined}, Total: proto.Int64(23)})
		return nil
	}}
	session := httptest.NewRecorder()
	if _, e := a.newSession(session, "retail"); e != nil {
		t.Fatal(e)
	}
	r := httptest.NewRequest("GET", "/demo/api/retail/sellable?page=2&stall=someone-else", nil)
	r.AddCookie(session.Result().Cookies()[0])
	w := httptest.NewRecorder()
	a.ServeHTTP(w, r)
	if w.Code != 200 || called != 1 {
		t.Fatal(w.Code, w.Body.String(), called)
	}
	var actual pb.ListProductListingsResp
	if e := unwire(json.RawMessage(w.Body.Bytes()), &actual); e != nil {
		t.Fatal(e)
	}
	if !proto.Equal(&actual, &pb.ListProductListingsResp{List: []*pb.ProductListing{own, joined}, Total: proto.Int64(23)}) {
		t.Fatal("domain object or source stall lost")
	}
	// A caller cannot choose an arbitrary stall or bypass the manager session.
	w = httptest.NewRecorder()
	a.ServeHTTP(w, httptest.NewRequest("GET", "/demo/api/retail/sellable", nil))
	if w.Code == 200 || called != 1 {
		t.Fatal("anonymous access")
	}
}
