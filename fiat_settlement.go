package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	hi "github.com/HiWorld-56/hi-proto/go/hi"
	ai "github.com/HiWorld-56/hi-proto/go/hi/ai"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"github.com/shopspring/decimal"
	"google.golang.org/protobuf/proto"
	"strings"
	"time"
)

type storedFiatSettlement struct {
	Record []byte `json:"record"`
}

func entityParty(e *hi.Entity) *pb.ProductSettlementParty {
	if e == nil {
		return nil
	}
	return &pb.ProductSettlementParty{Subject: &pb.ProductSettlementParty_Entity{Entity: proto.Clone(e).(*hi.Entity)}}
}
func externalParty(system, id, name string) *pb.ProductSettlementParty {
	return &pb.ProductSettlementParty{Subject: &pb.ProductSettlementParty_External{External: &pb.ProductExternalAccount{System: proto.String(system), AccountId: proto.String(id), Name: proto.String(name)}}}
}
func (a *App) retailAudit(ctx context.Context, consumer string, l *pb.ProductListing) (*pb.ProductFiatSettlement, error) {
	var seller *hi.Entity
	op := a.operator("retail")
	if l.Stall.GetDid() == op.Stall {
		seller = l.Stall
	} else {
		a.connectionMu.RLock()
		c, ok := a.connections["retail"]
		a.connectionMu.RUnlock()
		if ok && c.Stall.GetDid() == op.Stall {
			seller = c.Stall
		} else {
			out := &pb.ListAgentsResp{}
			e := a.market.Call(ctx, op.APIKey, "agent/list", &ai.ListAgentsReq{Agents: []string{op.Stall}, Pagination: &hi.Pagination{Page: proto.Int32(1), Limit: proto.Int32(1)}}, out)
			if e != nil {
				return nil, e
			}
			for _, robot := range out.Agents {
				v := robot.Base
				if v.GetDid() == op.Stall {
					seller = v
					break
				}
			}
		}
	}
	if seller == nil || seller.GetDid() != op.Stall || l.Stall.GetDid() == "" {
		return nil, errors.New("无法核实销售与供货摊位")
	}
	return &pb.ProductFiatSettlement{Reseller: proto.Clone(seller).(*hi.Entity), Supplier: proto.Clone(l.Stall).(*hi.Entity), Payer: a.consumerParty(consumer), Payee: entityParty(seller), ProductId: l.Product.Id, AttributionStatus: pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_RECORDED.Enum()}, nil
}
func (a *App) consumerParty(consumer string) *pb.ProductSettlementParty {
	// Anonymous teaching sessions may contain credentials: expose only a stable opaque account reference.
	return externalParty("hiclub-market-demo", "consumer:"+fingerprint([]byte(a.merchantID+":"+consumer)), "终端消费者")
}
func (a *App) retailFiat(o *RetailOrder, direction string) error {
	if direction == "retail-refund" {
		return a.reverseFiat("retail", o.ID, "retail-receipt", "retail-refund", pb.ProductFiatSettlementKind_PRODUCT_FIAT_SETTLEMENT_KIND_RETAIL_REFUND)
	}
	p := &pb.ProductFiatSettlement{}
	if len(o.Settlement) > 0 {
		if e := decode(o.Settlement, p); e != nil {
			return e
		}
	} else {
		a.recoverRetailAudit(o, p)
	}
	p.Reference = proto.String(o.ID)
	p.Source = &pb.TerminalOrderRef{SourceSystem: proto.String("hiclub-market-demo-retail"), OrderId: proto.String(o.ID)}
	p.Kind = pb.ProductFiatSettlementKind_PRODUCT_FIAT_SETTLEMENT_KIND_RETAIL_RECEIPT.Enum()
	p.Total = &pb.ProductFiatAmount{Currency: proto.String("CNY"), Amount: proto.String(decimal.NewFromInt(o.UnitCents * o.Quantity).Shift(-2).StringFixed(2))}
	return a.recordFiat("retail", "retail-receipt", p)
}
func (a *App) supplierFiat(provider string, j *SupplierJob) error {
	p, e := a.supplierAudit(j)
	if e != nil {
		return e
	}
	p.Reference = proto.String(j.ID)
	p.Kind = pb.ProductFiatSettlementKind_PRODUCT_FIAT_SETTLEMENT_KIND_SUPPLY_SETTLEMENT.Enum()
	p.Total = &pb.ProductFiatAmount{Currency: proto.String("CNY"), Amount: proto.String(decimal.NewFromInt(j.SupplyCents).Shift(-2).StringFixed(2))}
	return a.recordFiat("supplier:"+provider, "supply-settlement", p)
}
func (a *App) supplierAudit(j *SupplierJob) (*pb.ProductFiatSettlement, error) {
	p := &pb.ProductFiatSettlement{}
	if len(j.DeliveryOrder) > 0 {
		var d pb.ProductDeliveryOrder
		if e := decode(j.DeliveryOrder, &d); e != nil {
			return nil, e
		}
		p.Reseller = d.Seller
		p.Supplier = d.Supplier
		p.AttributionStatus = d.AttributionStatus
		p.Source = d.Source
		p.ProductId = d.Line.GetProduct().Id
		if p.Supplier == nil && d.Seller != nil {
			p.Supplier = proto.Clone(d.Seller).(*hi.Entity)
			p.AttributionStatus = pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_RECOVERED.Enum()
		}
		p.MarketOrder = &pb.ProductMarketOrderRef{Order: &pb.ProductMarketOrderRef_DeliveryId{DeliveryId: j.ID}}
	} else {
		var o pb.ProductPurchaseOrder
		if e := decode(j.Order, &o); e != nil {
			return nil, e
		}
		p.Reseller = o.Reseller
		p.Supplier = o.Supplier
		p.Source = o.Source
		p.ProductId = o.Line.GetProduct().Id
		p.AttributionStatus = o.AttributionStatus
		if p.Reseller == nil && o.GetChannel() == pb.ProductPurchaseChannel_PRODUCT_PURCHASE_CHANNEL_DISTRIBUTION && o.Buyer != nil {
			p.Reseller = proto.Clone(o.Buyer).(*hi.Entity)
			p.AttributionStatus = pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_RECOVERED.Enum()
		}
		p.MarketOrder = &pb.ProductMarketOrderRef{Order: &pb.ProductMarketOrderRef_PurchaseId{PurchaseId: j.ID}}
	}
	if p.Reseller == nil {
		p.AttributionStatus = pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_UNKNOWN_LEGACY.Enum()
	}
	p.Payer = entityParty(p.Supplier)
	p.Payee = externalParty("hiclub-market-demo", "merchant:"+a.merchantID+":supplier:"+j.Provider, "供应链 "+j.Provider)
	return p, nil
}
func (a *App) reverseSupplierFiat(provider string, j *SupplierJob) error {
	return a.reverseFiat("supplier:"+provider, j.ID, "supply-settlement", "supply-reversal", pb.ProductFiatSettlementKind_PRODUCT_FIAT_SETTLEMENT_KIND_SUPPLY_REVERSAL)
}
func (a *App) reverseFiat(owner, ref, forward, direction string, kind pb.ProductFiatSettlementKind) error {
	original, e := a.loadFiat(owner, owner+":"+ref+":"+forward)
	if e != nil {
		return e
	}
	p := proto.Clone(original).(*pb.ProductFiatSettlement)
	p.OriginalId = original.Id
	p.Id = nil
	p.CreatedAt = nil
	p.Kind = kind.Enum()
	p.Payer, p.Payee = p.Payee, p.Payer
	return a.recordFiat(owner, direction, p)
}
func (a *App) recordFiat(owner, direction string, p *pb.ProductFiatSettlement) error {
	p = proto.Clone(p).(*pb.ProductFiatSettlement)
	p.Id = proto.String(owner + ":" + p.GetReference() + ":" + direction)
	p.Simulated = proto.Bool(true)
	old, e := a.loadFiat(owner, p.GetId())
	if e == nil {
		if !proto.Equal(old.Total, p.Total) || old.GetKind() != p.GetKind() || old.GetOriginalId() != p.GetOriginalId() {
			return fmt.Errorf("模拟流水冲突: %s", p.GetReference())
		}
		if old.Reseller != nil && p.Reseller != nil && old.Reseller.GetDid() != p.Reseller.GetDid() || old.Supplier != nil && p.Supplier != nil && old.Supplier.GetDid() != p.Supplier.GetDid() {
			return errors.New("结算摊位与原账不一致")
		}
		if old.GetAttributionStatus() == pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_RECORDED && (!proto.Equal(old.Payer, p.Payer) || !proto.Equal(old.Payee, p.Payee) || !proto.Equal(old.Source, p.Source)) {
			return errors.New("资金方向或订单来源与原账不一致")
		}
		return nil
	}
	if !errors.Is(e, sql.ErrNoRows) {
		return e
	}
	amount, e := decimal.NewFromString(p.Total.GetAmount())
	if e != nil || !amount.IsPositive() || p.Total.GetCurrency() != "CNY" {
		return errors.New("法币金额无效")
	}
	if p.Reseller == nil || p.Supplier == nil || p.Reseller.GetDid() == "" || p.Supplier.GetDid() == "" || p.Payer == nil || p.Payee == nil {
		// A reversal of a real legacy row must preserve its unknown roles, not invent them.
		if p.GetOriginalId() == "" {
			return errors.New("结算参与方不完整，不能新增资金流水")
		}
		original, e := a.loadFiat(owner, p.GetOriginalId())
		if e != nil {
			return e
		}
		if original.GetReference() != p.GetReference() || !proto.Equal(p.Total, original.Total) || !proto.Equal(p.Payer, original.Payee) || !proto.Equal(p.Payee, original.Payer) || !proto.Equal(p.Reseller, original.Reseller) || !proto.Equal(p.Supplier, original.Supplier) {
			return errors.New("历史冲销与原流水不一致")
		}
	}
	if p.GetAttributionStatus() == pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_UNSPECIFIED {
		p.AttributionStatus = pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_RECORDED.Enum()
	}
	p.CreatedAt = proto.Int64(time.Now().Unix())
	b, e := json.Marshal(storedFiatSettlement{encode(p)})
	if e != nil {
		return e
	}
	r, e := a.store.db.Exec("INSERT OR IGNORE INTO fiat_entries(id,owner,payload,updated_at) VALUES(?,?,?,?)", p.GetId(), owner, b, p.GetCreatedAt())
	if e != nil {
		return e
	}
	n, e := r.RowsAffected()
	if e != nil {
		return e
	}
	if n == 0 {
		return a.recordFiat(owner, direction, p)
	}
	return nil
}
func (a *App) loadFiat(owner, id string) (*pb.ProductFiatSettlement, error) {
	var raw []byte
	if e := a.store.db.QueryRow("SELECT payload FROM fiat_entries WHERE id=? AND owner=?", id, owner).Scan(&raw); e != nil {
		return nil, e
	}
	return a.decodeFiat(owner, raw)
}
func (a *App) decodeFiat(owner string, raw []byte) (*pb.ProductFiatSettlement, error) {
	var stored storedFiatSettlement
	if e := json.Unmarshal(raw, &stored); e != nil {
		return nil, e
	}
	p := &pb.ProductFiatSettlement{}
	if len(stored.Record) > 0 {
		return p, decode(stored.Record, p)
	}
	var f FiatEntry
	if e := json.Unmarshal(raw, &f); e != nil {
		return nil, e
	}
	if strings.HasPrefix(owner, "supplier:") {
		var j SupplierJob
		if e := a.store.get("supplier_jobs", f.Reference, &j); e == nil && "supplier:"+j.Provider == owner {
			var err error
			p, err = a.supplierAudit(&j)
			if err != nil {
				return nil, err
			}
		}
	} else if owner == "retail" {
		if _, o, e := a.findRetail(f.Reference, ""); e == nil {
			a.recoverRetailAudit(o, p)
		}
	}
	p.Id = proto.String(f.ID)
	p.Reference = proto.String(f.Reference)
	p.CreatedAt = proto.Int64(f.CreatedAt)
	p.Simulated = proto.Bool(f.Simulated)
	p.Total = &pb.ProductFiatAmount{Currency: proto.String(f.Currency), Amount: proto.String(decimal.NewFromInt(f.AmountCents).Shift(-2).StringFixed(2))}
	kinds := map[string]pb.ProductFiatSettlementKind{"retail-receipt": 1, "retail-refund": 2, "supply-settlement": 3, "supply-reversal": 4}
	kind, ok := kinds[f.Direction]
	if !ok {
		return nil, errors.New("历史流水类型无法识别")
	}
	p.Kind = kind.Enum()
	if p.Reseller == nil || p.Supplier == nil {
		p.AttributionStatus = pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_UNKNOWN_LEGACY.Enum()
	} else {
		p.AttributionStatus = pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_RECOVERED.Enum()
	}
	if kind == 2 || kind == 4 {
		forward := "retail-receipt"
		if kind == 4 {
			forward = "supply-settlement"
		}
		p.OriginalId = proto.String(owner + ":" + f.Reference + ":" + forward)
		p.Payer, p.Payee = p.Payee, p.Payer
	}
	return p, nil
}
func (a *App) recoverRetailAudit(o *RetailOrder, p *pb.ProductFiatSettlement) {
	p.ProductId = proto.String(o.ProductID)
	p.Source = &pb.TerminalOrderRef{SourceSystem: proto.String("hiclub-market-demo-retail"), OrderId: proto.String(o.ID)}
	if len(o.Settlement) > 0 {
		if decode(o.Settlement, p) == nil {
			return
		}
	}
	if len(o.Delivery) > 0 {
		var d pb.ProductDeliveryOrder
		if decode(o.Delivery, &d) == nil {
			p.Reseller = d.Seller
			p.Supplier = d.Supplier
			if p.Supplier == nil && d.Seller != nil {
				p.Supplier = proto.Clone(d.Seller).(*hi.Entity)
			}
			p.MarketOrder = &pb.ProductMarketOrderRef{Order: &pb.ProductMarketOrderRef_DeliveryId{DeliveryId: d.GetId()}}
		}
	} else if len(o.Group) > 0 {
		var g pb.ProductPurchaseGroup
		if decode(o.Group, &g) == nil && len(g.Orders) == 1 {
			v := g.Orders[0]
			p.Reseller = v.Reseller
			if p.Reseller == nil {
				p.Reseller = v.Buyer
			}
			p.Supplier = v.Supplier
			p.MarketOrder = &pb.ProductMarketOrderRef{Order: &pb.ProductMarketOrderRef_PurchaseId{PurchaseId: v.GetId()}}
		}
	}
	p.Payer = a.consumerParty(o.Consumer)
	p.Payee = entityParty(p.Reseller)
	if p.Reseller == nil || p.Supplier == nil {
		p.AttributionStatus = pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_UNKNOWN_LEGACY.Enum()
	} else {
		p.AttributionStatus = pb.ProductAttributionStatus_PRODUCT_ATTRIBUTION_STATUS_RECOVERED.Enum()
	}
}
func (a *App) fiatPage(owner string, offset int) ([]any, error) {
	rows, e := a.store.list("fiat_entries", owner, 20, offset)
	if e != nil {
		return nil, e
	}
	out := []any{}
	for _, raw := range rows {
		p, e := a.decodeFiat(owner, raw)
		if e != nil {
			return nil, e
		}
		out = append(out, wire(p))
	}
	return out, nil
}
