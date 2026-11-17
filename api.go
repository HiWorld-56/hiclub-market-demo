package main

import (
	"encoding/json"
	"errors"
	hi "github.com/HiWorld-56/hi-proto/go/hi"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	did "github.com/HiWorld-56/hi-proto/go/hi/did"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
	"net/http"
	"strconv"
	"strings"
	"time"
)

func supplierRequest() *pb.SupplierRequest { return &pb.SupplierRequest{} }
func (a *App) serveAPI(w http.ResponseWriter, r *http.Request, path string) error {
	ctx := r.Context()
	if path == "/api/meta" && r.Method == "GET" {
		providers := []string{}
		for id := range a.cfg.Suppliers {
			providers = append(providers, id)
		}
		send(w, map[string]any{"version": version, "env": a.cfg.Environment, "providers": providers})
		return nil
	}
	if path == "/api/logout" && r.Method == "POST" {
		var in struct {
			Role string `json:"role"`
		}
		if e := body(r, &in); e != nil {
			return e
		}
		token, e := a.session(r, in.Role)
		if e != nil {
			return e
		}
		if _, e = a.store.db.Exec("DELETE FROM sessions WHERE id=?", fingerprint([]byte(token))); e != nil {
			return e
		}
		http.SetCookie(w, &http.Cookie{Name: cookieName(in.Role), Value: "", Path: "/demo", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, MaxAge: -1})
		send(w, map[string]any{"ok": true})
		return nil
	}
	if path == "/api/login" && r.Method == "POST" {
		return a.login(w, r)
	}
	if path == "/api/coins" && r.Method == "GET" {
		out := &did.ListCoinsResp{}
		if e := a.market.Call(ctx, "", "base/list_coins", &emptypb.Empty{}, out); e != nil {
			return e
		}
		send(w, wire(out))
		return nil
	}
	if path == "/api/shop/session" && r.Method == "POST" {
		if _, e := a.session(r, "consumer"); e != nil {
			if _, e = a.newSession(w, "consumer"); e != nil {
				return e
			}
		}
		send(w, map[string]any{"ok": true})
		return nil
	}
	if path == "/api/shop/catalog" && r.Method == "GET" {
		if !a.operator("retail").ready() {
			send(w, []any{})
			return nil
		}
		var out []any
		var e error
		if a.deliveries != nil {
			out, e = a.catalogPage(ctx, 20, pageOffset(r))
		} else {
			out, e = a.catalog(ctx)
		}
		if e != nil {
			return e
		}
		send(w, out)
		return nil
	}
	if path == "/api/shop/detail" && r.Method == "GET" {
		if !a.operator("retail").ready() {
			return errors.New("零售店尚未配置机器人")
		}
		id, e := mustID(r)
		if e != nil {
			return e
		}
		if _, e = a.sellingListing(ctx, id); e != nil {
			return e
		}
		out := &pb.ProductDetail{}
		if e = a.market.Call(ctx, a.operator("retail").APIKey, "product_supply/get_detail", &pb.GetProductReq{Id: proto.String(id)}, out); e != nil {
			return e
		}
		send(w, wire(out))
		return nil
	}
	if strings.HasPrefix(path, "/api/shop/") {
		token, e := a.session(r, "consumer")
		if e != nil {
			return e
		}
		consumer := fingerprint([]byte(token))
		if !a.operator("retail").ready() {
			return errors.New("零售店尚未配置机器人")
		}
		switch path {
		case "/api/shop/checkout":
			if r.Method != "POST" {
				return errors.New("请使用POST")
			}
			var in Checkout
			if e = body(r, &in); e != nil {
				return e
			}
			o, e := a.checkout(ctx, consumer, in)
			if e != nil {
				return e
			}
			out, e := a.retailView(ctx, *o, false)
			if e != nil {
				return e
			}
			send(w, out)
		case "/api/shop/orders":
			if r.Method != "GET" {
				return errors.New("请使用GET")
			}
			raw, e := a.store.list("retail_orders", consumer, 20, pageOffset(r))
			if e != nil {
				return e
			}
			out := []any{}
			for _, b := range raw {
				var o RetailOrder
				if e = json.Unmarshal(b, &o); e != nil {
					return e
				}
				v, e := a.retailView(ctx, o, false)
				if e != nil {
					return e
				}
				out = append(out, v)
			}
			send(w, out)
		case "/api/shop/refund":
			if r.Method != "POST" {
				return errors.New("请使用POST")
			}
			var in struct {
				ID string `json:"id"`
			}
			if e = body(r, &in); e != nil {
				return e
			}
			o, e := a.requestRetailRefund(ctx, in.ID, consumer)
			if e != nil {
				return e
			}
			send(w, map[string]any{"id": o.ID, "refundRequested": true})
		case "/api/shop/download":
			id, e := mustID(r)
			if e != nil {
				return e
			}
			_, o, e := a.findRetail(id, consumer)
			if e != nil {
				return e
			}
			if len(o.Delivery) > 0 {
				content, e := a.deliveryArtifact(ctx, o)
				if e != nil {
					return e
				}
				w.Header().Set("Content-Type", "text/plain; charset=utf-8")
				w.Header().Set("Content-Disposition", "attachment; filename=delivery.txt")
				_, e = w.Write([]byte(content))
				return e
			}
			var group pb.ProductPurchaseGroup
			if e = decode(o.Group, &group); e != nil {
				return e
			}
			for _, p := range group.Orders {
				current, e := a.getOrder(ctx, a.operator("retail").APIKey, p.GetId())
				if e != nil {
					return e
				}
				if a.deliveries != nil {
					content, e := a.deliveries.delivery(ctx, current)
					if e != nil {
						return e
					}
					w.Header().Set("Content-Type", "text/plain; charset=utf-8")
					w.Header().Set("Content-Disposition", "attachment; filename=delivery.txt")
					_, e = w.Write([]byte(content))
					return e
				}
				var j SupplierJob
				if a.store.get("supplier_jobs", p.GetId(), &j) == nil && j.Artifact != "" && current.GetStatus() == pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_COMPLETE && current.Fulfillment.GetDigital().GetDeliveryId() == j.DeliveryToken {
					w.Header().Set("Content-Type", "text/plain; charset=utf-8")
					w.Header().Set("Content-Disposition", "attachment; filename=demo-delivery.txt")
					_, e = w.Write([]byte(j.Artifact))
					return e
				}
			}
			return errors.New("数字交付物尚未到达演示收件箱")
		default:
			return errors.New("接口不存在")
		}
		return nil
	}
	if strings.HasPrefix(path, "/api/retail/") {
		if _, e := a.session(r, "retail"); e != nil {
			return e
		}
		if path == "/api/retail/connection" || path == "/api/retail/robots" {
			return a.serveConnection(w, r, "retail", strings.TrimPrefix(path, "/api/retail/"))
		}
		if path == "/api/retail/me" {
			send(w, a.connectionView("retail"))
			return nil
		}
		if !a.operator("retail").ready() {
			return errors.New("请先配置HiClub用户API Key与机器人摊位")
		}
		switch path {
		case "/api/retail/own-listings":
			out := &pb.ListProductListingsResp{}
			in := &pb.ListProductsReq{Stall: proto.String(a.operator("retail").Stall), Pagination: &hi.Pagination{Page: proto.Int32(int32(pageOffset(r)/20 + 1)), Limit: proto.Int32(20)}}
			if e := a.market.Call(ctx, a.operator("retail").APIKey, "product_market/list_my_listings", in, out); e != nil {
				return e
			}
			send(w, wire(out))
		case "/api/retail/distributions":
			out := &pb.ListProductDistributionResp{}
			in := &pb.ProductStallQuery{Stall: proto.String(a.operator("retail").Stall), Pagination: &hi.Pagination{Page: proto.Int32(int32(pageOffset(r)/20 + 1)), Limit: proto.Int32(20)}}
			if e := a.market.Call(ctx, a.operator("retail").APIKey, "product_distribution/list", in, out); e != nil {
				return e
			}
			send(w, wire(out))
		case "/api/retail/listing-status":
			if r.Method != "POST" {
				return errors.New("请使用POST")
			}
			in := &pb.SetProductListingStatusReq{}
			var raw json.RawMessage
			if e := body(r, &raw); e != nil {
				return e
			}
			if e := unwire(raw, in); e != nil {
				return e
			}
			found := false
			for page := int32(1); ; page++ {
				own := &pb.ListProductListingsResp{}
				req := &pb.ListProductsReq{Stall: proto.String(a.operator("retail").Stall), Pagination: &hi.Pagination{Page: &page, Limit: proto.Int32(100)}}
				if e := a.market.Call(ctx, a.operator("retail").APIKey, "product_market/list_my_listings", req, own); e != nil {
					return e
				}
				for _, l := range own.List {
					if l.GetUuid() == in.GetUuid() {
						found = true
						break
					}
				}
				if found || int64(page)*100 >= own.GetTotal() {
					break
				}
			}
			if !found {
				return errors.New("不是本店机器人的自有挂牌")
			}
			out := &pb.ProductListing{}
			if e := a.market.Call(ctx, a.operator("retail").APIKey, "product_market/set_listing_status", in, out); e != nil {
				return e
			}
			send(w, wire(out))
		case "/api/retail/sellable":
			out := &pb.ListProductListingsResp{}
			in := &pb.ListProductsReq{Stall: proto.String(a.operator("retail").Stall), Pagination: &hi.Pagination{Page: proto.Int32(int32(pageOffset(r)/20 + 1)), Limit: proto.Int32(20)}}
			if e := a.market.Call(ctx, a.operator("retail").APIKey, "product_market_directory/list_sellable_listings", in, out); e != nil {
				return e
			}
			send(w, wire(out))
		case "/api/retail/search":
			keyword := r.URL.Query().Get("keyword")
			in := &pb.SearchProductListingsReq{Pagination: &hi.Pagination{Page: proto.Int32(int32(pageOffset(r)/20 + 1)), Limit: proto.Int32(20)}}
			if keyword != "" {
				in.Keyword = proto.String(keyword)
			}
			out := &pb.ListProductListingsResp{}
			if e := a.market.Call(ctx, a.operator("retail").APIKey, "product_market_directory/search_listings", in, out); e != nil {
				return e
			}
			send(w, wire(out))
		case "/api/retail/join":
			if r.Method != "POST" {
				return errors.New("请使用POST")
			}
			var in struct {
				ID string `json:"id"`
			}
			if e := body(r, &in); e != nil {
				return e
			}
			out := &pb.ProductDistributionAgreement{}
			if e := a.market.Call(ctx, a.operator("retail").APIKey, "product_distribution/join", &pb.JoinProductDistributionReq{Reseller: proto.String(a.operator("retail").Stall), ProductId: proto.String(in.ID)}, out); e != nil {
				return e
			}
			send(w, wire(out))
		case "/api/retail/catalog":
			if r.Method == "GET" {
				raw, e := a.store.list("catalog", "retail", 20, pageOffset(r))
				if e != nil {
					return e
				}
				send(w, raw)
				return nil
			}
			var in CatalogItem
			if e := body(r, &in); e != nil {
				return e
			}
			if e := a.setCatalog(ctx, in); e != nil {
				return e
			}
			send(w, in)
		case "/api/retail/orders":
			raw, e := a.store.list("retail_orders", "", 20, pageOffset(r))
			if e != nil {
				return e
			}
			out := []any{}
			for _, b := range raw {
				var o RetailOrder
				if e = json.Unmarshal(b, &o); e != nil {
					return e
				}
				v, e := a.retailView(ctx, o, true)
				if e != nil {
					return e
				}
				out = append(out, v)
			}
			send(w, out)
		case "/api/retail/action":
			if r.Method != "POST" {
				return errors.New("请使用POST")
			}
			var in struct {
				ID     string `json:"id"`
				Action string `json:"action"`
			}
			if e := body(r, &in); e != nil {
				return e
			}
			key, o, e := a.findRetail(in.ID, "")
			if e != nil {
				return e
			}
			if in.Action == "retry" {
				_, e = a.submit(ctx, key, o)
			} else if in.Action == "refund" {
				e = a.finishRetailRefund(ctx, in.ID)
			} else if in.Action == "confirm" {
				var g pb.ProductPurchaseGroup
				if e = decode(o.Group, &g); e != nil {
					return e
				}
				for _, p := range g.Orders {
					if e = a.market.Call(ctx, a.operator("retail").APIKey, "product_trade/confirm", &pb.ProductPurchaseQuery{Id: p.Id}, &pb.ProductPurchaseOrder{}); e != nil {
						return e
					}
				}
			} else {
				return errors.New("操作无效")
			}
			if e != nil {
				return e
			}
			send(w, map[string]any{"ok": true})
		case "/api/retail/fiat":
			raw, e := a.fiatPage("retail", pageOffset(r))
			if e != nil {
				return e
			}
			send(w, raw)
		default:
			return errors.New("接口不存在")
		}
		return nil
	}
	if strings.HasPrefix(path, "/api/supplier/") {
		parts := strings.Split(strings.TrimPrefix(path, "/api/supplier/"), "/")
		if len(parts) != 2 {
			return errors.New("接口不存在")
		}
		provider, action := parts[0], parts[1]
		_, ok := a.cfg.Suppliers[provider]
		cfg := a.operator("supplier:" + provider)
		if !ok {
			return errors.New("供应链不存在")
		}
		if _, e := a.session(r, "supplier:"+provider); e != nil {
			return e
		}
		if action == "connection" || action == "robots" {
			return a.serveConnection(w, r, "supplier:"+provider, action)
		}
		if action == "me" {
			send(w, a.connectionView("supplier:"+provider))
			return nil
		}
		if !cfg.ready() {
			return errors.New("请先配置HiClub用户API Key与机器人摊位")
		}
		switch action {
		case "upload":
			if r.Method != "POST" {
				return errors.New("请使用POST")
			}
			var in UploadInput
			if e := body(r, &in); e != nil {
				return e
			}
			out, e := a.upload(ctx, provider, in)
			if e != nil {
				return e
			}
			send(w, out)
		case "products":
			raw, e := a.store.supplierRows("products", provider, cfg.Stall, 20, pageOffset(r))
			if e != nil {
				return e
			}
			out := []any{}
			for _, b := range raw {
				var p SupplierProduct
				if e = json.Unmarshal(b, &p); e != nil {
					return e
				}
				inv := &pb.ProductInventoryItem{}
				if e = a.market.Call(ctx, cfg.APIKey, "product_inventory/get", &pb.GetProductReq{Id: proto.String(p.ID)}, inv); e != nil {
					out = append(out, map[string]any{"id": p.ID, "problem": e.Error()})
					continue
				}
				d := &pb.ProductDetail{}
				if e = decode(p.Detail, d); e != nil {
					return e
				}
				out = append(out, map[string]any{"item": wire(inv), "detail": wire(d), "supplyCents": p.SupplyCents})
			}
			send(w, out)
		case "product-action":
			if r.Method != "POST" {
				return errors.New("请使用POST")
			}
			var in struct {
				ID          string          `json:"id"`
				Action      string          `json:"action"`
				RequestUUID string          `json:"requestUuid"`
				Delta       int64           `json:"delta"`
				Detail      json.RawMessage `json:"detail"`
			}
			if e := body(r, &in); e != nil {
				return e
			}
			a.jobMu.Lock()
			defer a.jobMu.Unlock()
			cfg = a.operator("supplier:" + provider)
			p, e := a.ownedProduct(provider, in.ID)
			if e != nil {
				return e
			}
			if p.Stall != cfg.Stall {
				return errors.New("商品不属于当前供货机器人")
			}
			switch in.Action {
			case "publish":
				out := &pb.ProductListing{}
				if e = a.market.Call(ctx, cfg.APIKey, "product_market/publish", &pb.GetProductReq{Id: proto.String(in.ID)}, out); e != nil {
					return e
				}
				send(w, wire(out))
			case "restock":
				if in.Delta < 1 || !validUUID(in.RequestUUID) {
					return errors.New("补货须提供固定UUID和正增加量")
				}
				out := &pb.ProductInventoryItem{}
				if e = a.market.Call(ctx, cfg.APIKey, "product_inventory/adjust_stock", &pb.AdjustProductStockReq{Id: proto.String(in.ID), RequestUuid: proto.String(in.RequestUUID), Delta: proto.Int64(in.Delta), Reason: proto.String("Demo供应链补货")}, out); e != nil {
					return e
				}
				send(w, wire(out))
			case "detail":
				d := &pb.ProductDetail{}
				if e = unwire(in.Detail, d); e != nil {
					return e
				}
				if len(d.Sections) == 0 {
					return errors.New("详情不能为空")
				}
				d.ProductId = proto.String(in.ID)
				d.UpdatedAt = proto.Int64(time.Now().Unix())
				p.Detail = encode(d)
				if e = a.store.put("products", p.ID, provider, p); e != nil {
					return e
				}
				send(w, wire(d))
			default:
				return errors.New("操作无效")
			}
		case "jobs":
			raw, e := a.store.supplierRows("supplier_jobs", provider, cfg.Stall, 20, pageOffset(r))
			if e != nil {
				return e
			}
			out := []any{}
			for _, b := range raw {
				var j SupplierJob
				if e = json.Unmarshal(b, &j); e != nil {
					return e
				}
				if len(j.DeliveryOrder) > 0 {
					jobCfg, e := a.jobOperator(&j)
					if e != nil {
						return e
					}
					p, e := a.getDelivery(ctx, jobCfg.APIKey, j.ID)
					if e != nil {
						out = append(out, map[string]any{"id": j.ID, "problem": e.Error()})
						continue
					}
					if j.Stopped && p.GetStatus() == pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_CANCELLED {
						if e = a.reverseSupplierFiat(provider, &j); e != nil {
							return e
						}
					}
					f := &pb.ProductFulfillment{}
					if e = decode(j.Result, f); e != nil {
						return e
					}
					out = append(out, map[string]any{"delivery": wire(p), "fulfillment": wire(f), "stopped": j.Stopped, "supplyCents": j.SupplyCents, "problem": j.LastError})
					continue
				}
				p, e := a.syncSupplierRefund(ctx, provider, &j)
				if e != nil {
					out = append(out, map[string]any{"id": j.ID, "problem": e.Error()})
					continue
				}
				f := &pb.ProductFulfillment{}
				if e = decode(j.Result, f); e != nil {
					return e
				}
				out = append(out, map[string]any{"order": wire(p), "fulfillment": wire(f), "stopped": j.Stopped, "supplyCents": j.SupplyCents, "problem": j.LastError})
			}
			send(w, out)
		case "deliver":
			if r.Method != "POST" {
				return errors.New("请使用POST")
			}
			var in struct {
				ID     string `json:"id"`
				Action string `json:"action"`
			}
			if e := body(r, &in); e != nil {
				return e
			}
			a.jobMu.Lock()
			e := a.deliver(ctx, provider, in.ID, in.Action)
			a.jobMu.Unlock()
			if e != nil {
				return e
			}
			send(w, map[string]any{"ok": true})
		case "fiat":
			raw, e := a.fiatPage("supplier:"+provider, pageOffset(r))
			if e != nil {
				return e
			}
			send(w, raw)
		default:
			return errors.New("接口不存在")
		}
		return nil
	}
	return errors.New("接口不存在")
}
func pageOffset(r *http.Request) int {
	n, _ := strconv.Atoi(r.URL.Query().Get("page"))
	if n < 1 {
		n = 1
	}
	if n > 500 {
		n = 500
	}
	return (n - 1) * 20
}
