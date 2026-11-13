package main

import (
	"context"
	"errors"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
)

func (a *App) getDelivery(ctx context.Context, key, id string) (*pb.ProductDeliveryOrder, error) {
	out := &pb.ProductDeliveryOrder{}
	e := a.market.Call(ctx, key, "product_delivery/get", &pb.ProductDeliveryQuery{Id: proto.String(id)}, out)
	return out, e
}
func (a *App) submitDelivery(ctx context.Context, key string, o *RetailOrder) (*RetailOrder, error) {
	var req pb.SubmitProductDeliveryReq
	if e := decode(o.DeliverySubmission, &req); e != nil {
		return nil, e
	}
	out := &pb.ProductDeliveryOrder{}
	if e := a.market.Call(ctx, a.operator("retail").APIKey, "product_delivery/submit", &req, out); e != nil {
		o.LastError = e.Error()
		var rejected *MarketError
		if errors.As(e, &rejected) {
			switch rejected.Code {
			case 3, 5, 7, 9, 16:
				o.SubmissionRejected = true
			}
		}
	} else {
		o.Delivery = encode(out)
		o.LastError = ""
		o.SubmissionRejected = false
	}
	if e := a.store.put("retail_orders", key, o.Consumer, o); e != nil {
		return nil, e
	}
	return o, nil
}
func (a *App) requestDeliveryRefund(ctx context.Context, key string, o *RetailOrder) (*RetailOrder, error) {
	if len(o.Delivery) > 0 {
		var ref pb.ProductDeliveryOrder
		if e := decode(o.Delivery, &ref); e != nil {
			return nil, e
		}
		current, e := a.getDelivery(ctx, a.operator("retail").APIKey, ref.GetId())
		if e != nil {
			return nil, e
		}
		if current.GetStatus() == pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_COMPLETE || current.Fulfillment.GetStatus() == pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_SHIPPED {
			return nil, errors.New("已交付订单请联系店家处理")
		}
	}
	o.RefundRequested = true
	if e := a.store.put("retail_orders", key, o.Consumer, o); e != nil {
		return nil, e
	}
	return o, nil
}
func (a *App) finishDeliveryRefund(ctx context.Context, key string, o *RetailOrder) error {
	if len(o.Delivery) == 0 {
		if !o.SubmissionRejected {
			return errors.New("订单提交结果未知，请先恢复原请求")
		}
	} else {
		var ref pb.ProductDeliveryOrder
		if e := decode(o.Delivery, &ref); e != nil {
			return e
		}
		current, e := a.getDelivery(ctx, a.operator("retail").APIKey, ref.GetId())
		if e != nil {
			return e
		}
		if current.GetStatus() != pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_CANCELLED {
			if e = a.market.Call(ctx, a.operator("retail").APIKey, "product_delivery/cancel", &pb.ProductDeliveryQuery{Id: ref.Id}, &pb.ProductDeliveryOrder{}); e != nil {
				return e
			}
		}
	}
	if e := a.store.fiat("retail", o.ID, "retail-refund", o.UnitCents*o.Quantity); e != nil {
		return e
	}
	o.RetailRefunded = true
	return a.store.put("retail_orders", key, o.Consumer, o)
}
func (a *App) deliveryArtifact(ctx context.Context, o *RetailOrder) (string, error) {
	var ref pb.ProductDeliveryOrder
	if e := decode(o.Delivery, &ref); e != nil {
		return "", e
	}
	current, e := a.getDelivery(ctx, a.operator("retail").APIKey, ref.GetId())
	if e != nil {
		return "", e
	}
	if current.Seller.GetDid() != a.operator("retail").Stall || current.Source.GetOrderId() != o.ID || current.GetStatus() != pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_COMPLETE || current.Fulfillment.GetDigital().GetDeliveryId() == "" {
		return "", errors.New("数字交付尚未完成或订单不匹配")
	}
	if a.deliveries != nil {
		return a.deliveries.deliveryContent(ctx, current.GetId(), current.Seller.GetDid(), current.Fulfillment.GetDigital().GetDeliveryId())
	}
	var j SupplierJob
	if e = a.store.get("supplier_jobs", current.GetId(), &j); e != nil {
		return "", e
	}
	if j.DeliveryToken != current.Fulfillment.GetDigital().GetDeliveryId() || j.Artifact == "" {
		return "", errors.New("交付物尚未到达")
	}
	return j.Artifact, nil
}
