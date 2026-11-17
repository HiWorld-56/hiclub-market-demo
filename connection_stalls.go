package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strings"

	hi "github.com/HiWorld-56/hi-proto/go/hi"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
)

// Connections retained by stall serve the original product callbacks after an
// operator changes the currently selected stall. Club rechecks each credential.
func (a *App) supplierOperator(provider, stall string) (Operator, error) {
	role := "supplier:" + provider
	current := a.operator(role)
	if stall == "" {
		return Operator{}, errors.New("原供货机器人缺失")
	}
	if current.Stall == stall {
		return current, nil
	}
	var c MarketConnection
	if e := a.store.get("connections", role+":"+stall, &c); e == nil {
		if c.Role != role || c.Stall.GetDid() != stall || c.Stall.GetType() != "robot" || c.APIKey == "" {
			return Operator{}, errors.New("原供货连接无效")
		}
		current.Stall, current.APIKey = stall, c.APIKey
		return current, nil
	} else if !errors.Is(e, sql.ErrNoRows) {
		return Operator{}, e
	}
	base, ok := a.baseOperator(role)
	if ok && base.Stall == stall && base.ready() {
		return base, nil
	}
	return Operator{}, errors.New("原供货机器人需要恢复有效的用户API Key")
}
func supplierJobStall(j *SupplierJob) (string, error) {
	if len(j.DeliveryOrder) > 0 {
		var o pb.ProductDeliveryOrder
		if e := decode(j.DeliveryOrder, &o); e != nil {
			return "", e
		}
		if o.Seller.GetDid() == "" {
			return "", errors.New("履约订单缺少原机器人")
		}
		return o.Seller.GetDid(), nil
	}
	var o pb.ProductPurchaseOrder
	if e := decode(j.Order, &o); e != nil {
		return "", e
	}
	if o.Supplier.GetDid() == "" {
		return "", errors.New("采购订单缺少原供货机器人")
	}
	return o.Supplier.GetDid(), nil
}
func (a *App) jobOperator(j *SupplierJob) (Operator, error) {
	stall, e := supplierJobStall(j)
	if e != nil {
		return Operator{}, e
	}
	return a.supplierOperator(j.Provider, stall)
}
func (a *App) requestOperator(provider string, in *pb.SupplierRequest) (Operator, error) {
	var stall string
	switch {
	case in.GetProductRegistered() != nil:
		p, e := a.ownedProduct(provider, in.GetProductRegistered().GetId())
		if e != nil {
			return Operator{}, e
		}
		stall = p.Stall
	case in.GetFulfillOrder() != nil:
		stall = in.GetFulfillOrder().Supplier.GetDid()
	case in.GetFulfillDelivery() != nil:
		stall = in.GetFulfillDelivery().Seller.GetDid()
	default:
		id := in.GetGetFulfillment().GetId()
		if in.GetGetDelivery() != nil {
			id = in.GetGetDelivery().GetId()
		}
		var j SupplierJob
		if e := a.store.get("supplier_jobs", id, &j); e != nil || j.Provider != provider {
			return Operator{}, errors.New("订单供应链不匹配或不存在")
		}
		return a.jobOperator(&j)
	}
	return a.supplierOperator(provider, stall)
}

// Existing protocol snapshots establish ownership. Never assign an old product
// to the new selection or infer its stall from a name/current operator.
func (a *App) migrateSupplierStalls() error {
	for provider := range a.cfg.Suppliers {
		owners := map[string]string{}
		for offset := 0; ; offset += 100 {
			rows, e := a.store.list("operations", provider, 100, offset)
			if e != nil {
				return e
			}
			for _, raw := range rows {
				var op Operation
				if e = json.Unmarshal(raw, &op); e != nil {
					return e
				}
				if len(op.Response) == 0 {
					continue
				}
				var resp pb.ListProductInventoryResp
				if e = decode(op.Response, &resp); e != nil {
					return e
				}
				for _, item := range resp.List {
					id, stall := item.Product.GetId(), item.Stall.GetDid()
					if id == "" || stall == "" {
						return errors.New("历史上传回执缺少商品或机器人")
					}
					if old := owners[id]; old != "" && old != stall {
						return errors.New("历史商品机器人归属冲突")
					}
					owners[id] = stall
				}
			}
			if len(rows) < 100 {
				break
			}
		}
		for offset := 0; ; offset += 100 {
			rows, e := a.store.supplierMigrationRows("products", provider, offset)
			if e != nil {
				return e
			}
			// Collect updates before writing: Store has a single SQLite connection.
			for _, raw := range rows {
				var p SupplierProduct
				if e = json.Unmarshal(raw, &p); e != nil {
					return e
				}
				if p.Stall != "" {
					continue
				}
				p.Stall = owners[p.ID]
				if p.Stall == "" {
					return fmt.Errorf("商品%s缺少可核对的原机器人，请恢复原上传回执", p.ID)
				}
				if e = a.store.put("products", p.ID, provider, p); e != nil {
					return e
				}
			}
			if len(rows) < 100 {
				break
			}
		}
		// Jobs already contain complete typed order snapshots.
		for offset := 0; ; offset += 100 {
			rows, e := a.store.supplierMigrationRows("supplier_jobs", provider, offset)
			if e != nil {
				return e
			}
			for _, raw := range rows {
				var j SupplierJob
				if e = json.Unmarshal(raw, &j); e != nil {
					return e
				}
				stall, e := supplierJobStall(&j)
				if e != nil {
					return e
				}
				if j.Stall == stall {
					continue
				}
				if j.Stall != "" {
					return errors.New("履约任务机器人归属冲突")
				}
				j.Stall = stall
				if e = a.store.put("supplier_jobs", j.ID, provider, j); e != nil {
					return e
				}
			}
			if len(rows) < 100 {
				break
			}
		}
	}
	return nil
}

// Stable id ordering prevents updated_at changes during migration from
// moving rows across page boundaries.
func (s *Store) supplierMigrationRows(t, provider string, offset int) ([]json.RawMessage, error) {
	if t != "products" && t != "supplier_jobs" {
		return nil, errors.New("无效供货记录")
	}
	rows, e := s.db.Query("SELECT payload FROM "+table(t)+" WHERE owner=? ORDER BY id LIMIT 100 OFFSET ?", provider, offset)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var raw []byte
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		out = append(out, json.RawMessage(raw))
	}
	return out, rows.Err()
}
func (s *Store) supplierRows(t, provider, stall string, limit, offset int) ([]json.RawMessage, error) {
	if t != "products" && t != "supplier_jobs" {
		return nil, errors.New("无效供货记录")
	}
	rows, e := s.db.Query("SELECT payload FROM "+table(t)+" WHERE owner=? AND json_extract(payload,'$.stall')=? ORDER BY updated_at DESC,id LIMIT ? OFFSET ?", provider, stall, limit, offset)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var raw []byte
		if e = rows.Scan(&raw); e != nil {
			return nil, e
		}
		out = append(out, json.RawMessage(raw))
	}
	return out, rows.Err()
}

// Query the owning service so orders not yet delivered to this demo's callback
// also block a switch. Historical terminal states do not block it.
func (a *App) supplierHasOpenOrders(ctx context.Context, current Operator) (bool, error) {
	if !current.ready() {
		return false, nil
	}
	for page := int32(1); ; page++ {
		out := &pb.ListProductPurchasesResp{}
		req := &pb.ListProductPurchasesReq{Stall: proto.String(current.Stall), Pagination: &hi.Pagination{Page: proto.Int32(page), Limit: proto.Int32(20)}}
		if e := a.market.Call(ctx, current.APIKey, "product_trade/list", req, out); e != nil {
			return false, fmt.Errorf("无法确认原机器人未完成订单: %w", e)
		}
		for _, o := range out.List {
			switch o.GetStatus() {
			case pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_COMPLETE, pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_CANCELLED, pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUNDED:
			default:
				return true, nil
			}
		}
		if len(out.List) == 0 || int64(page)*20 >= out.GetTotal() {
			break
		}
	}
	for page := int32(1); ; page++ {
		out := &pb.ListProductDeliveriesResp{}
		req := &pb.ProductStallQuery{Stall: proto.String(current.Stall), Pagination: &hi.Pagination{Page: proto.Int32(page), Limit: proto.Int32(20)}}
		if e := a.market.Call(ctx, current.APIKey, "product_delivery/list", req, out); e != nil {
			return false, fmt.Errorf("无法确认原机器人未完成履约: %w", e)
		}
		for _, o := range out.List {
			switch o.GetStatus() {
			case pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_COMPLETE, pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_CANCELLED:
			default:
				return true, nil
			}
		}
		if len(out.List) == 0 || int64(page)*20 >= out.GetTotal() {
			break
		}
	}
	return false, nil
}
func (a *App) canSwitchConnection(ctx context.Context, role string, current Operator) (bool, error) {
	if strings.HasPrefix(role, "supplier:") {
		used, e := a.supplierHasOpenOrders(ctx, current)
		return !used, e
	}
	used, e := a.hasConnectionHistory(role)
	return !used, e
}
