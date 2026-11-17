package main

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
	"google.golang.org/protobuf/types/known/emptypb"
)

type SupplierProduct struct {
	Stall       string `json:"stall"` // Pure ownership reference; authoritative Entity stays in the inventory/order snapshot.
	ID          string `json:"id"`
	Provider    string `json:"provider"`
	Detail      []byte `json:"detail"`
	SupplyCents int64  `json:"supplyCents"`
}
type UploadItem struct {
	Upload      json.RawMessage `json:"upload"`
	Detail      json.RawMessage `json:"detail"`
	SupplyCents int64           `json:"supplyCents"`
}
type UploadInput struct {
	RequestUUID string       `json:"requestUuid"`
	Products    []UploadItem `json:"products"`
}
type Operation struct {
	Request  []byte       `json:"request"`
	Response []byte       `json:"response,omitempty"`
	Metadata []UploadItem `json:"metadata"`
}
type SupplierJob struct {
	Stall         string `json:"stall"` // Indexed locator derived from the original typed order.
	ID            string `json:"id"`
	Provider      string `json:"provider"`
	DeliveryOrder []byte `json:"deliveryOrder,omitempty"`
	Order         []byte `json:"order"`
	Result        []byte `json:"result"`
	Stopped       bool   `json:"stopped"`
	SupplyCents   int64  `json:"supplyCents"`
	DeliveryToken string `json:"deliveryToken,omitempty"`
	Artifact      string `json:"artifact,omitempty"`
	LastError     string `json:"lastError,omitempty"`
}

func (a *App) upload(ctx context.Context, provider string, in UploadInput) ([]any, error) {
	a.jobMu.Lock()
	defer a.jobMu.Unlock()
	cfg := a.operator("supplier:" + provider)
	if !validUUID(in.RequestUUID) || len(in.Products) < 1 || len(in.Products) > 100 {
		return nil, errors.New("一次上传1至100件，请提供固定UUID")
	}
	req := &pb.BatchCreateProductsReq{RequestUuid: proto.String(in.RequestUUID), Stall: proto.String(cfg.Stall), Integration: &pb.SupplierIntegration{Enabled: proto.Bool(true), DetailEndpoint: proto.String(a.cfg.PublicURL + "/callback/" + provider + "/detail"), Endpoint: proto.String(a.cfg.PublicURL + "/callback/" + provider + "/fulfillment"), Authorization: proto.String(cfg.CallbackToken)}}
	for _, item := range in.Products {
		if item.SupplyCents <= 0 || item.SupplyCents > 100000000 {
			return nil, errors.New("模拟供货法币单价无效")
		}
		u := &pb.ProductUpload{}
		if e := unwire(item.Upload, u); e != nil {
			return nil, e
		}
		d := &pb.ProductDetail{}
		if e := unwire(item.Detail, d); e != nil {
			return nil, e
		}
		if len(d.Sections) == 0 || d.GetVersion() == "" {
			return nil, errors.New("详情至少包含一个章节和版本")
		}
		if u.Quantity == nil || u.GetQuantity() < 0 || u.Fulfillment == nil {
			return nil, errors.New("请配置初始供货额度和交付类型")
		}
		req.Products = append(req.Products, u)
	}
	opID := "upload:" + provider + ":" + in.RequestUUID
	op := Operation{Request: encode(req), Metadata: in.Products}
	var old Operation
	if e := a.store.get("operations", opID, &old); e == nil {
		b, _ := json.Marshal(op.Metadata)
		c, _ := json.Marshal(old.Metadata)
		if string(op.Request) != string(old.Request) || string(b) != string(c) {
			return nil, errors.New("原上传请求内容不能更换")
		}
		op = old
	} else if !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	} else if e = a.store.put("operations", opID, provider, op); e != nil {
		return nil, e
	}
	resp := &pb.ListProductInventoryResp{}
	if len(op.Response) > 0 {
		if e := decode(op.Response, resp); e != nil {
			return nil, e
		}
	} else {
		if e := a.market.Call(ctx, cfg.APIKey, "product_inventory/create_batch", req, resp); e != nil {
			return nil, e
		}
		op.Response = encode(resp)
		if e := a.store.put("operations", opID, provider, op); e != nil {
			return nil, e
		}
	}
	if len(resp.List) != len(op.Metadata) {
		return nil, errors.New("市场批量返回数量不匹配")
	}
	out := []any{}
	for i, item := range resp.List {
		if item.Stall.GetDid() != cfg.Stall {
			return nil, errors.New("市场返回其他摊位")
		}
		pid := item.Product.GetId()
		d := &pb.ProductDetail{}
		if e := unwire(op.Metadata[i].Detail, d); e != nil {
			return nil, e
		}
		d.ProductId = proto.String(pid)
		d.UpdatedAt = proto.Int64(time.Now().Unix())
		p := SupplierProduct{ID: pid, Provider: provider, Detail: encode(d), SupplyCents: op.Metadata[i].SupplyCents, Stall: item.Stall.GetDid()}
		var existing SupplierProduct
		if e := a.store.get("products", pid, &existing); e != nil {
			if !errors.Is(e, sql.ErrNoRows) {
				return nil, e
			}
			if e = a.store.put("products", pid, provider, p); e != nil {
				return nil, e
			}
		} else if existing.Provider != provider {
			return nil, errors.New("商品供应链归属冲突")
		}
		out = append(out, wire(item))
	}
	return out, nil
}
func (a *App) ownedProduct(provider, id string) (SupplierProduct, error) {
	var p SupplierProduct
	e := a.store.get("products", id, &p)
	if e != nil || p.Provider != provider {
		return p, errors.New("商品不属于当前供应链")
	}
	return p, nil
}
func (a *App) supplierDetail(provider, id string) (*pb.ProductDetail, error) {
	p, e := a.ownedProduct(provider, id)
	if e != nil {
		return nil, e
	}
	d := &pb.ProductDetail{}
	e = decode(p.Detail, d)
	return d, e
}
func (a *App) callback(ctx context.Context, provider string, in *pb.SupplierRequest) (*pb.SupplierResponse, error) {
	cfg, err := a.requestOperator(provider, in)
	if err != nil {
		return nil, err
	}
	if in.GetFulfillDelivery() != nil || in.GetGetDelivery() != nil {
		return a.callbackDelivery(ctx, provider, in)
	}
	if in.GetRequestId() == "" {
		return nil, errors.New("缺少请求ID")
	}
	out := &pb.SupplierResponse{RequestId: in.RequestId}
	if p := in.GetProductRegistered(); p != nil {
		current := &pb.ProductInventoryItem{}
		if e := a.market.Call(ctx, cfg.APIKey, "product_inventory/get", &pb.GetProductReq{Id: p.Id}, current); e != nil {
			return nil, e
		}
		if current.Stall.GetDid() != cfg.Stall {
			return nil, errors.New("商品摊位不匹配")
		}
		out.Result = &pb.SupplierResponse_Acknowledged{Acknowledged: &emptypb.Empty{}}
		return out, nil
	}
	id := ""
	if in.GetFulfillOrder() != nil {
		id = in.GetFulfillOrder().GetId()
	} else if in.GetGetFulfillment() != nil {
		id = in.GetGetFulfillment().GetId()
	} else {
		return nil, errors.New("不支持的履约操作")
	}
	var job SupplierJob
	err = a.store.get("supplier_jobs", id, &job)
	if err == nil {
		if job.Provider != provider {
			return nil, errors.New("订单供应链不匹配")
		}
		if in.GetGetFulfillment() != nil {
			if _, e := a.syncSupplierRefund(ctx, provider, &job); e != nil {
				return nil, e
			}
		}
		if e := a.supplierFiat(provider, &job); e != nil {
			return nil, e
		}
		result := &pb.ProductFulfillment{}
		if e := decode(job.Result, result); e != nil {
			return nil, e
		}
		out.Result = &pb.SupplierResponse_Fulfillment{Fulfillment: &pb.ProductFulfillmentReport{OrderId: proto.String(id), Fulfillment: result}}
		return out, nil
	}
	if !errors.Is(err, sql.ErrNoRows) {
		return nil, err
	}
	if in.GetFulfillOrder() == nil {
		return nil, errors.New("尚未受理此采购单")
	}
	// 回调仅作触发。用有权管理c的凭据查询市场原单，核对已认款事实。
	o, e := a.getOrder(ctx, cfg.APIKey, id)
	if e != nil {
		return nil, e
	}
	if o.Supplier.GetDid() != cfg.Stall || o.Payment.GetStatus() != pb.SettlementPaymentStatus_SETTLEMENT_PAYMENT_STATUS_PAID || o.GetStatus() != pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_FULFILLMENT {
		return nil, errors.New("采购单未认款或当前不能发货")
	}
	p, e := a.ownedProduct(provider, o.Line.GetProduct().GetId())
	if e != nil {
		return nil, e
	}
	incoming := in.GetFulfillOrder()
	if incoming.Supplier.GetDid() != o.Supplier.GetDid() || !proto.Equal(incoming.Target, o.Target) || !proto.Equal(incoming.Line, o.Line) {
		return nil, errors.New("履约请求与市场原单不一致")
	}
	r := &pb.ProductFulfillment{Status: pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_ACCEPTED.Enum(), EventId: proto.String("demo-accepted-" + id), Revision: proto.Int64(1)}
	job = SupplierJob{ID: id, Provider: provider, Stall: o.Supplier.GetDid(), Order: encode(o), Result: encode(r), SupplyCents: p.SupplyCents * o.Line.GetQuantity()}
	if e = a.store.put("supplier_jobs", id, provider, job); e != nil {
		return nil, e
	}
	if e = a.supplierFiat(provider, &job); e != nil {
		return nil, e
	}
	out.Result = &pb.SupplierResponse_Fulfillment{Fulfillment: &pb.ProductFulfillmentReport{OrderId: proto.String(id), Fulfillment: r}}
	return out, nil
}

type DeliveryInput struct {
	ID             string `json:"id"`
	Action         string `json:"action"`
	Carrier        string `json:"carrier"`
	TrackingNumber string `json:"trackingNumber"`
	Content        string `json:"content"`
}

func (a *App) deliver(ctx context.Context, provider, id, action string) error {
	return a.deliverWithInput(ctx, provider, id, action, nil)
}
func (a *App) deliverWithInput(ctx context.Context, provider, id, action string, in *DeliveryInput) error {
	var j SupplierJob
	if e := a.store.get("supplier_jobs", id, &j); e != nil || j.Provider != provider {
		return errors.New("履约任务不存在或无权访问")
	}
	if len(j.DeliveryOrder) > 0 {
		return a.deliverOwn(ctx, &j, action, in)
	}
	cfg, e := a.jobOperator(&j)
	if e != nil {
		return e
	}
	o, e := a.getOrder(ctx, cfg.APIKey, id)
	if e != nil {
		return e
	}
	r := &pb.ProductFulfillment{}
	if e = decode(j.Result, r); e != nil {
		return e
	}
	if action == "retry" {
		return a.report(ctx, &j)
	}
	if action == "refund" {
		if r.GetStatus() == pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_SHIPPED || r.GetStatus() == pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_COMPLETE {
			return errors.New("已交付任务不能按未出库退款")
		}
		if o.GetStatus() != pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUND_REQUESTED {
			return errors.New("等待买方申请退款")
		}
		j.Stopped = true
		if e = a.store.put("supplier_jobs", id, provider, j); e != nil {
			return e
		}
		return a.market.Call(ctx, cfg.APIKey, "product_trade/approve_refund", &pb.ProductPurchaseQuery{Id: proto.String(id)}, &pb.ProductPurchaseOrder{})
	}
	if o.GetStatus() != pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_FULFILLMENT || j.Stopped {
		return errors.New("当前任务不可继续交付")
	}
	return a.applyDeliveryAction(ctx, &j, o.Line.Product, o.Line.Fulfillment, o.Line.GetQuantity(), action, in)
}
func (a *App) applyDeliveryAction(ctx context.Context, job *SupplierJob, product *pb.Product, spec *pb.ProductFulfillmentSpec, quantity int64, action string, in *DeliveryInput) error {
	j := *job
	id, provider := j.ID, j.Provider
	r := &pb.ProductFulfillment{}
	if e := decode(j.Result, r); e != nil {
		return e
	}
	var e error
	switch action {
	case "ship":
		if spec.GetType() != pb.ProductDeliveryType_PRODUCT_DELIVERY_TYPE_PHYSICAL {
			return errors.New("仅实物可模拟寄件")
		}
		if r.GetStatus() == pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_SHIPPED {
			return a.report(ctx, &j)
		}
		if r.GetStatus() != pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_ACCEPTED {
			return errors.New("任务不在待发货状态")
		}
		r.Status = pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_SHIPPED.Enum()
		r.Result = &pb.ProductFulfillment_Shipment{Shipment: &pb.ProductShipment{Carrier: proto.String("Demo模拟物流"), TrackingNumber: proto.String("DEMO-" + id)}}
		r.Reason = proto.String("模拟物流，未实际寄件")
		if in != nil {
			if len(in.Carrier) < 1 || len(in.Carrier) > 100 || len(in.TrackingNumber) < 1 || len(in.TrackingNumber) > 200 {
				return errors.New("请填写物流公司与单号")
			}
			r.Result = &pb.ProductFulfillment_Shipment{Shipment: &pb.ProductShipment{Carrier: proto.String(in.Carrier), TrackingNumber: proto.String(in.TrackingNumber)}}
			r.Reason = proto.String("供货方已登记物流信息")
		}
	case "complete":
		if spec.GetType() != pb.ProductDeliveryType_PRODUCT_DELIVERY_TYPE_PHYSICAL || r.GetStatus() != pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_SHIPPED {
			return errors.New("请先模拟实物发货")
		}
		r.Status = pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_COMPLETE.Enum()
	case "digital":
		if spec.GetType() != pb.ProductDeliveryType_PRODUCT_DELIVERY_TYPE_DIGITAL {
			return errors.New("仅数字商品可投递演示收件箱")
		}
		if r.GetStatus() == pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_COMPLETE {
			return a.report(ctx, &j)
		}
		if r.GetStatus() != pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_ACCEPTED {
			return errors.New("数字任务不能重复交付")
		}
		j.DeliveryToken = newID()
		j.Artifact = fmt.Sprintf("HiClub 数字交付演示\n商品：%s\n采购单：%s\n数量：%d\n演示兑换码：%s\n投递到本Demo收件箱，未发送外部邮件。\n", product.GetInfo().GetName(), id, quantity, newID())
		r.Status = pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_COMPLETE.Enum()
		r.Result = &pb.ProductFulfillment_Digital{Digital: &pb.ProductDigitalDelivery{DeliveryId: proto.String(j.DeliveryToken), State: proto.String("delivered")}}
		r.Reason = proto.String("演示交付物已保存至Demo收件箱，未发送外部邮件")
		if in != nil {
			if len(in.Content) < 1 || len(in.Content) > 1<<20 {
				return errors.New("请填写1字节至1MiB数字交付内容")
			}
			j.Artifact = in.Content
			r.Reason = proto.String("数字商品已投递本店订单收件箱")
		}
	default:
		return errors.New("未知交付操作")
	}
	r.Revision = proto.Int64(r.GetRevision() + 1)
	r.EventId = proto.String("demo-" + newID())
	j.Result = encode(r)
	// 先持久保存唯一交付物和事件，再报告市场；报告失败重试同一事件。
	if e = a.store.put("supplier_jobs", id, provider, j); e != nil {
		return e
	}
	return a.report(ctx, &j)
}
func (a *App) report(ctx context.Context, j *SupplierJob) error {
	r := &pb.ProductFulfillment{}
	if e := decode(j.Result, r); e != nil {
		return e
	}
	var out proto.Message = &pb.ProductPurchaseOrder{}
	path := "product_trade/report_fulfillment"
	if len(j.DeliveryOrder) > 0 {
		out = &pb.ProductDeliveryOrder{}
		path = "product_delivery/report_fulfillment"
	}
	if a.deliveries != nil && j.Artifact != "" {
		var e error
		if len(j.DeliveryOrder) > 0 {
			var order pb.ProductDeliveryOrder
			if e = decode(j.DeliveryOrder, &order); e != nil {
				return e
			}
			e = a.deliveries.saveDeliveryContent(a.merchantID, order.GetId(), order.Seller.GetDid(), j.DeliveryToken, j.Artifact)
		} else {
			var order pb.ProductPurchaseOrder
			if e = decode(j.Order, &order); e != nil {
				return e
			}
			e = a.deliveries.saveDelivery(a.merchantID, &order, j.DeliveryToken, j.Artifact)
		}
		if e != nil {
			return e
		}
	}
	cfg, e := a.jobOperator(j)
	if e != nil {
		return e
	}
	e = a.market.Call(ctx, cfg.APIKey, path, &pb.ProductFulfillmentReport{OrderId: proto.String(j.ID), Fulfillment: r}, out)
	j.LastError = ""
	if e != nil {
		j.LastError = e.Error()
	}
	if save := a.store.put("supplier_jobs", j.ID, j.Provider, j); save != nil {
		return save
	}
	return e
}
func (a *App) syncSupplierRefund(ctx context.Context, provider string, j *SupplierJob) (*pb.ProductPurchaseOrder, error) {
	cfg, e := a.jobOperator(j)
	if e != nil {
		return nil, e
	}
	p, e := a.getOrder(ctx, cfg.APIKey, j.ID)
	if e != nil {
		return nil, e
	}
	if j.Stopped && p.GetStatus() == pb.ProductPurchaseStatus_PRODUCT_PURCHASE_STATUS_REFUNDED {
		if e = a.reverseSupplierFiat(provider, j); e != nil {
			return nil, e
		}
	}
	return p, nil
}
func validUUID(s string) bool {
	if len(s) != 36 {
		return false
	}
	for i, c := range s {
		if i == 8 || i == 13 || i == 18 || i == 23 {
			if c != '-' {
				return false
			}
		} else if !((c >= '0' && c <= '9') || (c >= 'a' && c <= 'f') || (c >= 'A' && c <= 'F')) {
			return false
		}
	}
	return true
}
func fingerprint(b []byte) string { s := sha256.Sum256(b); return hex.EncodeToString(s[:]) }
