package main

import (
	"context"
	"database/sql"
	"errors"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
)

func (a *App) callbackDelivery(ctx context.Context, provider string, in *pb.SupplierRequest) (*pb.SupplierResponse, error) {
	if in.GetRequestId() == "" {
		return nil, errors.New("缺少请求ID")
	}
	id := in.GetFulfillDelivery().GetId()
	if in.GetGetDelivery() != nil {
		id = in.GetGetDelivery().GetId()
	}
	var j SupplierJob
	e := a.store.get("supplier_jobs", id, &j)
	if e != nil && !errors.Is(e, sql.ErrNoRows) {
		return nil, e
	}
	if e == nil {
		if j.Provider != provider || len(j.DeliveryOrder) == 0 {
			return nil, errors.New("订单供应链或类型不匹配")
		}
	} else {
		if in.GetFulfillDelivery() == nil {
			return nil, errors.New("尚未受理此履约订单")
		}
		cfg, e := a.requestOperator(provider, in)
		if e != nil {
			return nil, e
		}
		current, e := a.getDelivery(ctx, cfg.APIKey, id)
		if e != nil {
			return nil, e
		}
		if current.Seller.GetDid() != cfg.Stall || current.GetStatus() != pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_FULFILLMENT {
			return nil, errors.New("非本摊位订单或已停止履约")
		}
		if !proto.Equal(current.Line, in.GetFulfillDelivery().Line) || !proto.Equal(current.Target, in.GetFulfillDelivery().Target) || current.Source.GetOrderId() != in.GetFulfillDelivery().Source.GetOrderId() {
			return nil, errors.New("履约请求与市场原单不一致")
		}
		p, e := a.ownedProduct(provider, current.Line.GetProduct().GetId())
		if e != nil {
			return nil, e
		}
		result := &pb.ProductFulfillment{Status: pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_ACCEPTED.Enum(), Revision: proto.Int64(1), EventId: proto.String("accepted-" + id)}
		j = SupplierJob{ID: id, Provider: provider, Stall: current.Seller.GetDid(), DeliveryOrder: encode(current), Result: encode(result), SupplyCents: p.SupplyCents * current.Line.GetQuantity()}
		if e = a.store.put("supplier_jobs", id, provider, j); e != nil {
			return nil, e
		}
	}
	if e = a.supplierFiat(provider, &j); e != nil {
		return nil, e
	}
	if in.GetGetDelivery() != nil {
		cfg, e := a.jobOperator(&j)
		if e != nil {
			return nil, e
		}
		current, e := a.getDelivery(ctx, cfg.APIKey, id)
		if e != nil {
			return nil, e
		}
		if j.Stopped && current.GetStatus() == pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_CANCELLED {
			if e = a.reverseSupplierFiat(provider, &j); e != nil {
				return nil, e
			}
		}
	}
	result := &pb.ProductFulfillment{}
	if e = decode(j.Result, result); e != nil {
		return nil, e
	}
	return &pb.SupplierResponse{RequestId: in.RequestId, Result: &pb.SupplierResponse_Fulfillment{Fulfillment: &pb.ProductFulfillmentReport{OrderId: proto.String(id), Fulfillment: result}}}, nil
}
func (a *App) deliverOwn(ctx context.Context, j *SupplierJob, action string, in *DeliveryInput) error {
	cfg, e := a.jobOperator(j)
	if e != nil {
		return e
	}
	current, e := a.getDelivery(ctx, cfg.APIKey, j.ID)
	if e != nil {
		return e
	}
	if current.Seller.GetDid() != cfg.Stall {
		return errors.New("不是本摊位履约订单")
	}
	if action == "retry" {
		return a.report(ctx, j)
	}
	r := &pb.ProductFulfillment{}
	if e = decode(j.Result, r); e != nil {
		return e
	}
	if action == "stop" {
		if r.GetStatus() == pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_SHIPPED || r.GetStatus() == pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_COMPLETE {
			return errors.New("已出库订单不可停止并释放库存")
		}
		if current.GetStatus() == pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_CANCELLED {
			return errors.New("订单已取消")
		}
		if !j.Stopped {
			j.Stopped = true
			r.Status = pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_FAILED.Enum()
			r.Revision = proto.Int64(r.GetRevision() + 1)
			r.EventId = proto.String("stopped-" + newID())
			r.Reason = proto.String("供货方确认停止履约")
			j.Result = encode(r)
			if e = a.store.put("supplier_jobs", j.ID, j.Provider, j); e != nil {
				return e
			}
		}
		return a.report(ctx, j)
	}
	if r.GetStatus() == pb.ProductFulfillmentStatus_PRODUCT_FULFILLMENT_STATUS_COMPLETE && (action == "digital" || action == "complete") {
		return a.report(ctx, j)
	}
	if j.Stopped || current.GetStatus() != pb.ProductDeliveryStatus_PRODUCT_DELIVERY_STATUS_FULFILLMENT {
		return errors.New("当前订单不可继续交付")
	}
	return a.applyDeliveryAction(ctx, j, current.Line.Product, current.Line.Fulfillment, current.Line.GetQuantity(), action, in)
}
