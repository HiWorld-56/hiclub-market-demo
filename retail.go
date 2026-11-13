package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	hi "github.com/HiWorld-56/hi-proto/go/hi"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	did "github.com/HiWorld-56/hi-proto/go/hi/did"
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/proto"
)

type CatalogItem struct {
	ProductID string `json:"productId"`
	UnitCents int64  `json:"unitCents"`
	Enabled   bool   `json:"enabled"`
}
type RetailOrder struct {
	Settlement []byte `json:"settlement,omitempty"`

	ID                 string `json:"id"`
	Consumer           string `json:"consumer"`
	RequestUUID        string `json:"requestUuid"`
	ProductID          string `json:"productId"`
	Quantity           int64  `json:"quantity"`
	UnitCents          int64  `json:"unitCents"`
	CreatedAt          int64  `json:"createdAt"`
	DeliverySubmission []byte `json:"deliverySubmission,omitempty"`
	Delivery           []byte `json:"delivery,omitempty"`
	Submission         []byte `json:"submission"`
	Group              []byte `json:"group,omitempty"`
	RetailPaid         bool   `json:"retailPaid"`
	RefundRequested    bool   `json:"refundRequested"`
	RetailRefunded     bool   `json:"retailRefunded"`
	SubmissionRejected bool   `json:"submissionRejected"`
	LastError          string `json:"lastError,omitempty"`
}
type Checkout struct {
	RequestUUID string          `json:"requestUuid"`
	ProductID   string          `json:"productId"`
	Quantity    int64           `json:"quantity"`
	Target      json.RawMessage `json:"target"`
}

func (a *App) catalog(ctx context.Context) ([]any, error) { return a.catalogPage(ctx, 100, 0) }

// 市场目录决定销售范围；本地只存零售覆盖项，不再作为可见商品白名单。
func (a *App) sellingListing(ctx context.Context, id string) (*pb.ProductListing, error) {
	out := &pb.ProductListing{}
	e := a.market.Call(ctx, a.operator("retail").APIKey, "product_market_directory/get_listing", &pb.GetProductListingReq{ProductId: proto.String(id), SellingStall: proto.String(a.operator("retail").Stall)}, out)
	return out, e
}
func (a *App) retailPrice(l *pb.ProductListing) (CatalogItem, error) {
	id := l.Product.GetId()
	var c CatalogItem
	e := a.store.get("catalog", id, &c)
	if e == nil {
		return c, nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return c, e
	}
	c = CatalogItem{ProductID: id, Enabled: true}
	// 只沿用已标明的人民币参考价，不从代币换算，不猜汇率。
	value, err := decimal.NewFromString(l.Product.GetInfo().GetPricing().GetCnyAmount())
	scaled := value.Mul(decimal.NewFromInt(100))
	if err == nil && scaled.IsPositive() && scaled.LessThanOrEqual(decimal.NewFromInt(100000000)) && scaled.Equal(scaled.Truncate(0)) {
		c.UnitCents = scaled.IntPart()
	}
	return c, nil
}
func (a *App) catalogPage(ctx context.Context, limit, offset int) ([]any, error) {
	resp := &pb.ListProductListingsResp{}
	if e := a.market.Call(ctx, a.operator("retail").APIKey, "product_market_directory/list_stall_listings", &pb.ListProductsReq{Stall: proto.String(a.operator("retail").Stall), Pagination: &hi.Pagination{Page: proto.Int32(int32(offset/limit + 1)), Limit: proto.Int32(int32(limit))}}, resp); e != nil {
		return nil, e
	}
	out := []any{}
	for _, l := range resp.List {
		c, e := a.retailPrice(l)
		if e != nil {
			return nil, e
		}
		public := proto.Clone(l).(*pb.ProductListing)
		if public.Product != nil && public.Product.Info != nil {
			public.Product.Info.Pricing = nil
		}
		out = append(out, map[string]any{"listing": wire(public), "unitCents": c.UnitCents, "checkoutEnabled": c.Enabled && c.UnitCents > 0 && l.GetPurchasable()})
	}
	return out, nil
}
func (a *App) setCatalog(ctx context.Context, c CatalogItem) error {
	if c.UnitCents < 1 || c.UnitCents > 100000000 {
		return errors.New("零售价须在0.01至1000000元之间")
	}
	if _, e := a.sellingListing(ctx, c.ProductID); e != nil {
		return e
	}
	return a.store.put("catalog", c.ProductID, "retail", c)
}
func validTarget(t *pb.ProductDeliveryTarget, kind pb.ProductDeliveryType) error {
	switch kind {
	case pb.ProductDeliveryType_PRODUCT_DELIVERY_TYPE_DIGITAL:
		d := t.GetDigital()
		if d == nil || len(d.GetEmail()) > 254 {
			return errors.New("请填写数字商品接收邮箱")
		}
		// 市场按协议继续完整校验邮箱。
		if len(d.GetEmail()) < 5 {
			return errors.New("请填写有效邮箱")
		}
	case pb.ProductDeliveryType_PRODUCT_DELIVERY_TYPE_PHYSICAL:
		p := t.GetPhysical()
		if p == nil || p.GetName() == "" || p.GetPhone() == "" || p.GetCountry() == "" || p.GetRegion() == "" || p.GetAddress() == "" {
			return errors.New("请填写完整收件地址")
		}
	default:
		return errors.New("商品交付类型未配置")
	}
	return nil
}
func (a *App) checkout(ctx context.Context, consumer string, in Checkout) (*RetailOrder, error) {
	if !validUUID(in.RequestUUID) || in.Quantity < 1 || in.Quantity > 1000 {
		return nil, errors.New("请求编号或数量无效")
	}
	id := consumer + ":" + in.RequestUUID
	var old RetailOrder
	if e := a.store.get("retail_orders", id, &old); e == nil {
		var sub pb.TerminalOrderSubmission
		if len(old.DeliverySubmission) > 0 {
			var d pb.SubmitProductDeliveryReq
			if e = decode(old.DeliverySubmission, &d); e != nil {
				return nil, e
			}
			sub.Target = d.Target
		} else if e = decode(old.Submission, &sub); e != nil {
			return nil, e
		}
		target := &pb.ProductDeliveryTarget{}
		if e = unwire(in.Target, target); e != nil {
			return nil, e
		}
		if old.ProductID != in.ProductID || old.Quantity != in.Quantity || !proto.Equal(sub.Target, target) {
			return nil, errors.New("同一次付款的内容不能更换")
		}
		return a.submit(ctx, id, &old)
	} else if !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	}
	l, e := a.sellingListing(ctx, in.ProductID)
	if e != nil {
		return nil, e
	}
	cat, e := a.retailPrice(l)
	if e != nil {
		return nil, e
	}
	if !cat.Enabled || cat.UnitCents <= 0 {
		return nil, errors.New("商品尚未开放在线下单或未设置人民币零售价")
	}
	if !l.GetPurchasable() || l.AvailableQuantity == nil || l.GetAvailableQuantity() < in.Quantity {
		return nil, errors.New("市场可售数量不足或商品不可采购")
	}
	target := &pb.ProductDeliveryTarget{}
	if e = unwire(in.Target, target); e != nil {
		return nil, e
	}
	if e = validTarget(target, l.Fulfillment.GetType()); e != nil {
		return nil, e
	}
	audit, e := a.retailAudit(ctx, consumer, l)
	if e != nil {
		return nil, e
	}
	if l.Stall.GetDid() == a.operator("retail").Stall {
		o := &RetailOrder{Settlement: encode(audit), ID: newID(), Consumer: consumer, RequestUUID: in.RequestUUID, ProductID: in.ProductID, Quantity: in.Quantity, UnitCents: cat.UnitCents, CreatedAt: time.Now().Unix()}
		req := &pb.SubmitProductDeliveryReq{RequestUuid: proto.String(in.RequestUUID), Seller: proto.String(a.operator("retail").Stall), Source: &pb.TerminalOrderRef{SourceSystem: proto.String("hiclub-market-demo-retail"), OrderId: proto.String(o.ID)}, Item: &pb.ProductDeliveryInput{ProductId: proto.String(in.ProductID), Quantity: proto.Int64(in.Quantity)}, Target: target}
		o.DeliverySubmission = encode(req)
		if e = a.store.put("retail_orders", id, consumer, o); e != nil {
			return nil, e
		}
		return a.submit(ctx, id, o)
	}
	unit := l.Product.GetInfo().GetPricing().GetDigital()
	if unit == nil || unit.Coin == nil {
		return nil, errors.New("供货代币价格缺失")
	}
	amount, e := decimal.NewFromString(unit.GetAmount())
	if e != nil || !amount.IsPositive() {
		return nil, errors.New("供货金额无效")
	}
	order := &RetailOrder{Settlement: encode(audit), ID: newID(), Consumer: consumer, RequestUUID: in.RequestUUID, ProductID: in.ProductID, Quantity: in.Quantity, UnitCents: cat.UnitCents, CreatedAt: time.Now().Unix()}
	sub := &pb.TerminalOrderSubmission{
		RequestUuid: proto.String(in.RequestUUID), Reseller: proto.String(a.operator("retail").Stall),
		Source: &pb.TerminalOrderRef{SourceSystem: proto.String("hiclub-market-demo-retail"), OrderId: proto.String(order.ID)},
		Lines:  []*pb.ProductPurchaseInput{{LineId: proto.String("1"), ProductId: proto.String(in.ProductID), Quantity: proto.Int64(in.Quantity), MaximumTotal: proto.Clone(unit).(*did.CoinAmount)}},
		Target: target,
	}
	sub.Lines[0].MaximumTotal.Amount = proto.String(amount.Mul(decimal.NewFromInt(in.Quantity)).String())
	order.Submission = encode(sub)
	// 先保存原始订单与稳定采购输入，再记模拟法币流水、再请求市场。
	if e = a.store.put("retail_orders", id, consumer, order); e != nil {
		return nil, e
	}
	return a.submit(ctx, id, order)
}
func (a *App) submit(ctx context.Context, id string, o *RetailOrder) (*RetailOrder, error) {
	if o.RetailRefunded {
		return nil, errors.New("零售单已退款，不能再次采购")
	}
	if e := a.retailFiat(o, "retail-receipt"); e != nil {
		return nil, e
	}
	o.RetailPaid = true
	if e := a.store.put("retail_orders", id, o.Consumer, o); e != nil {
		return nil, e
	}
	if len(o.Group) != 0 || len(o.Delivery) != 0 {
		return o, nil
	}
	if len(o.DeliverySubmission) > 0 {
		return a.submitDelivery(ctx, id, o)
	}
	var in pb.TerminalOrderSubmission
	if e := decode(o.Submission, &in); e != nil {
		return nil, e
	}
	group := &pb.ProductPurchaseGroup{}
	if e := a.market.Call(ctx, a.operator("retail").APIKey, "product_trade/submit", &in, group); e != nil {
		o.LastError = e.Error()
		var rejected *MarketError
		if errors.As(e, &rejected) {
			switch rejected.Code {
			case 3, 5, 7, 9, 16:
				o.SubmissionRejected = true
			}
		}
		if save := a.store.put("retail_orders", id, o.Consumer, o); save != nil {
			return nil, save
		}
		return o, nil
	}
	o.Group = encode(group)
	o.LastError = ""
	o.SubmissionRejected = false
	if e := a.store.put("retail_orders", id, o.Consumer, o); e != nil {
		return nil, e
	}
	return o, nil
}
func (a *App) retailView(ctx context.Context, o RetailOrder, operator bool) (map[string]any, error) {
	result := map[string]any{"id": o.ID, "productId": o.ProductID, "quantity": o.Quantity, "unitCents": o.UnitCents, "totalCents": o.UnitCents * o.Quantity, "createdAt": o.CreatedAt, "retailPaid": o.RetailPaid, "retailRefunded": o.RetailRefunded, "refundRequested": o.RefundRequested}
	if o.LastError != "" {
		result["problem"] = "订单提交未完成，店家正在处理"
		if operator {
			result["problem"] = o.LastError
		}
	}
	if len(o.Delivery) > 0 {
		var ref pb.ProductDeliveryOrder
		if e := decode(o.Delivery, &ref); e != nil {
			return nil, e
		}
		current, e := a.getDelivery(ctx, a.operator("retail").APIKey, ref.GetId())
		if e != nil {
			return nil, e
		}
		if operator {
			result["deliveries"] = []any{wire(current)}
		} else {
			result["deliveries"] = []any{map[string]any{"status": current.GetStatus().String(), "fulfillment": wire(current.Fulfillment), "name": current.Line.GetProduct().GetInfo().GetName(), "images": current.Line.GetProduct().GetInfo().Images}}
		}
		result["purchases"] = []any{}
		return result, nil
	}
	if len(o.Group) == 0 {
		result["purchases"] = []any{}
		return result, nil
	}
	var group pb.ProductPurchaseGroup
	if e := decode(o.Group, &group); e != nil {
		return nil, e
	}
	purchases := []any{}
	for _, ref := range group.Orders {
		p, e := a.getOrder(ctx, a.operator("retail").APIKey, ref.GetId())
		if e != nil {
			if operator {
				purchases = append(purchases, map[string]any{"id": ref.GetId(), "problem": e.Error()})
			} else {
				purchases = append(purchases, map[string]any{"problem": "暂时无法更新采购状态"})
			}
			continue
		}
		if operator {
			purchases = append(purchases, wire(p))
		} else {
			// 消费者视图只公开其零售单的进度和交付结果，不公开渠道进价、钱包与代币付款。
			purchases = append(purchases, map[string]any{"status": p.GetStatus().String(), "fulfillment": wire(p.Fulfillment), "name": p.Line.GetProduct().GetInfo().GetName(), "images": p.Line.GetProduct().GetInfo().Images})
		}
	}
	result["purchases"] = purchases
	return result, nil
}
func (a *App) findRetail(id, consumer string) (string, *RetailOrder, error) {
	query := "SELECT payload FROM retail_orders WHERE json_extract(payload,'$.id')=?"
	args := []any{id}
	if consumer != "" {
		query += " AND owner=?"
		args = append(args, consumer)
	}
	var b []byte
	if e := a.store.db.QueryRow(query, args...).Scan(&b); e != nil {
		return "", nil, errors.New("订单不存在或无权访问")
	}
	var o RetailOrder
	if e := json.Unmarshal(b, &o); e != nil {
		return "", nil, e
	}
	return o.Consumer + ":" + o.RequestUUID, &o, nil
}
func (a *App) requestRetailRefund(ctx context.Context, id, consumer string) (*RetailOrder, error) {
	key, o, e := a.findRetail(id, consumer)
	if e != nil {
		return nil, e
	}
	if len(o.DeliverySubmission) > 0 {
		return a.requestDeliveryRefund(ctx, key, o)
	}
	// 先核对全部原采购单。已交付或付款未知时不能登记成“已申请退款”。
	if len(o.Group) > 0 {
		var group pb.ProductPurchaseGroup
		if e = decode(o.Group, &group); e != nil {
			return nil, e
		}
		for _, ref := range group.Orders {
			current, err := a.getOrder(ctx, a.operator("retail").APIKey, ref.GetId())
			if err != nil {
				return nil, err
			}
			switch current.GetStatus() {
			case pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_APPROVAL, pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_FULFILLMENT, pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_CANCELLED, pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUNDED, pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUND_REQUESTED, pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUND_PAYMENT:
			default:
				return nil, errors.New("当前订单不能普通撤单；付款处理中须等待原交易核验，已交付订单请联系店家")
			}
		}
	}
	o.RefundRequested = true
	if e = a.store.put("retail_orders", key, o.Consumer, o); e != nil {
		return nil, e
	}
	if len(o.Group) == 0 {
		return o, nil
	}
	var group pb.ProductPurchaseGroup
	if e = decode(o.Group, &group); e != nil {
		return nil, e
	}
	for _, ref := range group.Orders {
		p, e := a.getOrder(ctx, a.operator("retail").APIKey, ref.GetId())
		if e != nil {
			return nil, e
		}
		var path string
		switch p.GetStatus() {
		case pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_APPROVAL:
			path = "product_trade/cancel"
		case pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_FULFILLMENT:
			path = "product_trade/request_refund"
		case pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_CANCELLED, pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUNDED:
			continue
		case pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUND_REQUESTED, pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUND_PAYMENT:
			continue
		default:
			return o, errors.New("当前订单不能普通撤单；付款处理中须等待原交易核验，已交付订单请联系店家")
		}
		if path == "product_trade/cancel" {
			e = a.market.Call(ctx, a.operator("retail").APIKey, path, &pb.ProductPurchaseQuery{Id: p.Id}, &pb.ProductPurchaseOrder{})
		} else {
			e = a.market.Call(ctx, a.operator("retail").APIKey, path, &pb.ProductRefundRequest{OrderId: p.Id, Reason: proto.String("Demo零售消费者申请未出库退款")}, &pb.ProductPurchaseOrder{})
		}
		if e != nil {
			return nil, e
		}
	}
	return o, nil
}
func (a *App) finishRetailRefund(ctx context.Context, id string) error {
	key, o, e := a.findRetail(id, "")
	if e != nil {
		return e
	}
	if !o.RefundRequested {
		return errors.New("消费者未申请退款")
	}
	if len(o.DeliverySubmission) > 0 {
		return a.finishDeliveryRefund(ctx, key, o)
	}
	if len(o.Group) == 0 {
		if !o.SubmissionRejected {
			return errors.New("采购提交结果未知，请先恢复原请求")
		}
		if e = a.retailFiat(o, "retail-refund"); e != nil {
			return e
		}
		o.RetailRefunded = true
		return a.store.put("retail_orders", key, o.Consumer, o)
	}
	var group pb.ProductPurchaseGroup
	if e = decode(o.Group, &group); e != nil {
		return e
	}
	for _, ref := range group.Orders {
		p, e := a.getOrder(ctx, a.operator("retail").APIKey, ref.GetId())
		if e != nil {
			return e
		}
		if p.GetStatus() != pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUNDED && p.GetStatus() != pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_CANCELLED {
			return fmt.Errorf("采购单%s尚未完成退款或撤单", p.GetId())
		}
	}
	if e = a.retailFiat(o, "retail-refund"); e != nil {
		return e
	}
	o.RetailRefunded = true
	return a.store.put("retail_orders", key, o.Consumer, o)
}
