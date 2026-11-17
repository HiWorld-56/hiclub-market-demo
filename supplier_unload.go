package main

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	hi "github.com/HiWorld-56/hi-proto/go/hi"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
)

// Unloading belongs to this supplier demo. Club owns listing state and purchase
// eligibility; never delist another supplier's goods on the same robot.
func (a *App) unloadSupplierListings(ctx context.Context, role string, current Operator) error {
	if !current.ready() {
		return nil
	}
	provider := strings.TrimPrefix(role, "supplier:")
	listings := []*pb.ProductListing{}
	for page := int32(1); ; page++ {
		out := &pb.ListProductListingsResp{}
		req := &pb.ListProductsReq{Stall: proto.String(current.Stall), Pagination: &hi.Pagination{Page: proto.Int32(page), Limit: proto.Int32(100)}}
		if e := a.market.Call(ctx, current.APIKey, "product_market/list_my_listings", req, out); e != nil {
			return fmt.Errorf("无法查询原机器人挂牌，连接未更换: %w", e)
		}
		for _, l := range out.List {
			var p SupplierProduct
			e := a.store.get("products", l.Product.GetId(), &p)
			if errors.Is(e, sql.ErrNoRows) {
				continue
			}
			if e != nil {
				return e
			}
			if p.Provider != provider {
				continue
			}
			if p.Stall != current.Stall || l.Stall.GetDid() != current.Stall || l.GetUuid() == "" {
				return errors.New("原机器人商品挂牌归属异常，连接未更换")
			}
			if l.GetStatus() != pb.ProductListingStatus_PRODUCT_LISTING_STATUS_DELISTED {
				listings = append(listings, l)
			}
		}
		if len(out.List) == 0 || int64(page)*100 >= out.GetTotal() {
			break
		}
	}
	for _, l := range listings {
		out := &pb.ProductListing{}
		req := &pb.SetProductListingStatusReq{Uuid: l.Uuid, Status: pb.ProductListingStatus_PRODUCT_LISTING_STATUS_DELISTED.Enum()}
		if e := a.market.Call(ctx, current.APIKey, "product_market/set_listing_status", req, out); e != nil {
			return fmt.Errorf("商品%s卸货未完成，连接未更换；已下架商品保持下架，可重试: %w", l.Product.GetId(), e)
		}
		if out.GetUuid() != l.GetUuid() || out.Product.GetId() != l.Product.GetId() || out.Stall.GetDid() != current.Stall || out.GetStatus() != pb.ProductListingStatus_PRODUCT_LISTING_STATUS_DELISTED {
			return errors.New("商品下架结果无法确认，连接未更换，请重试")
		}
	}
	// Orders can arrive while the independent listing requests are in progress.
	// Keep the old connection if any such order now needs processing.
	open, e := a.supplierHasOpenOrders(ctx, current)
	if e != nil {
		return e
	}
	if open {
		return errors.New("卸货期间原机器人产生未完成订单，连接未更换，请先处理订单")
	}
	return nil
}
