package main

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"net/http"
	"strings"

	hi "github.com/HiWorld-56/hi-proto/go/hi"
	ai "github.com/HiWorld-56/hi-proto/go/hi/ai"
	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/proto"
)

// A connection is this external demo's private credential and a reference to a Club stall.
// Robot identity is retained as the authoritative Entity, never reconstructed from form fields.
type MarketConnection struct {
	Role   string     `json:"role"`
	APIKey string     `json:"apiKey"`
	Stall  *hi.Entity `json:"stall"`
}
type ConnectionInput struct {
	APIKey string `json:"apiKey"`
	Stall  string `json:"stall"`
}

func (a *App) baseOperator(role string) (Operator, bool) {
	if role == "retail" {
		return a.cfg.Retail, true
	}
	if strings.HasPrefix(role, "supplier:") {
		v, ok := a.cfg.Suppliers[strings.TrimPrefix(role, "supplier:")]
		return v, ok
	}
	return Operator{}, false
}
func (a *App) operator(role string) Operator {
	op, _ := a.baseOperator(role)
	a.connectionMu.RLock()
	defer a.connectionMu.RUnlock()
	if c, ok := a.connections[role]; ok {
		op.APIKey = c.APIKey
		op.Stall = c.Stall.GetDid()
	}
	return op
}
func (o Operator) ready() bool { return o.APIKey != "" && o.Stall != "" }
func (a *App) loadConnections() error {
	roles := []string{"retail"}
	for p := range a.cfg.Suppliers {
		roles = append(roles, "supplier:"+p)
	}
	loaded := map[string]MarketConnection{}
	for _, role := range roles {
		var c MarketConnection
		e := a.store.get("connections", role, &c)
		if errors.Is(e, sql.ErrNoRows) {
			continue
		}
		if e != nil {
			return e
		}
		if c.Role != role || c.APIKey == "" || c.Stall.GetDid() == "" || c.Stall.GetType() != "robot" {
			return errors.New("保存的市场连接无效")
		}
		loaded[role] = c
	}
	a.connectionMu.Lock()
	a.connections = loaded
	a.connectionMu.Unlock()
	return a.migrateSupplierStalls()
}
func (a *App) connectionView(role string) map[string]any {
	op := a.operator(role)
	out := map[string]any{"configured": op.ready(), "keyConfigured": op.APIKey != "", "stall": nil}
	a.connectionMu.RLock()
	c, ok := a.connections[role]
	a.connectionMu.RUnlock()
	if ok {
		out["stall"] = wire(c.Stall)
	} else if op.Stall != "" {
		out["stallRef"] = op.Stall
	}
	return out
}
func (a *App) ownedRobots(ctx context.Context, key string, ids []string, page int32) (*pb.ListAgentsResp, error) {
	if len(key) < 20 || len(key) > 4096 {
		return nil, errors.New("请填写本人HiClub用户API Key")
	}
	out := &pb.ListAgentsResp{}
	in := &ai.ListAgentsReq{Agents: ids, Pagination: &hi.Pagination{Page: proto.Int32(page), Limit: proto.Int32(20)}}
	if e := a.market.Call(ctx, key, "agent/list", in, out); e != nil {
		return nil, errors.New("无法查询本人机器人，请检查用户API Key及当前环境")
	}
	return out, nil
}
func (a *App) hasConnectionHistory(role string) (bool, error) {
	// Retail connection changes retain the existing guard; this supply-side
	// change does not migrate the consumer storefront/order model.
	checks := [][2]string{{"catalog", "retail"}, {"retail_orders", ""}, {"fiat_entries", "retail"}}
	for _, v := range checks {
		query := "SELECT EXISTS(SELECT 1 FROM " + table(v[0])
		args := []any{}
		if v[1] != "" {
			query += " WHERE owner=?"
			args = append(args, v[1])
		}
		query += ")"
		var exists bool
		if e := a.store.db.QueryRow(query, args...).Scan(&exists); e != nil {
			return false, e
		}
		if exists {
			return true, nil
		}
	}
	return false, nil
}
func (a *App) saveConnection(ctx context.Context, role string, in ConnectionInput) error {
	if _, ok := a.baseOperator(role); !ok {
		return errors.New("经营角色不存在")
	}
	a.jobMu.Lock()
	defer a.jobMu.Unlock()
	current := a.operator(role)
	key := strings.TrimSpace(in.APIKey)
	if key == "" {
		key = current.APIKey
	}
	if in.Stall == "" {
		return errors.New("请选择本人硬件机器人")
	}
	// Agents is intersected with the authenticated user's current relationships by Club.
	list, e := a.ownedRobots(ctx, key, []string{in.Stall}, 1)
	if e != nil {
		return e
	}
	var entity *hi.Entity
	for _, robot := range list.Agents {
		if robot.Base.GetDid() == in.Stall && robot.Base.GetType() == "robot" {
			entity = robot.Base
			break
		}
	}
	if entity == nil {
		return errors.New("机器人不存在、不属于本人或不是硬件机器人")
	}
	if current.Stall != in.Stall {
		allowed, e := a.canSwitchConnection(ctx, role, current)
		if e != nil {
			return e
		}
		if !allowed {
			if strings.HasPrefix(role, "supplier:") {
				return errors.New("原机器人存在未完成订单，不能更换；可更新同一机器人的用户API Key")
			}
			return errors.New("已有零售商品或交易记录，不能更换摊位；可更新同一摊位的用户API Key")
		}
		if strings.HasPrefix(role, "supplier:") {
			if e := a.unloadSupplierListings(ctx, role, current); e != nil {
				return e
			}
		}
	}
	// Retain the original connection for that robot's product callbacks.
	a.connectionMu.RLock()
	previous, hasPrevious := a.connections[role]
	a.connectionMu.RUnlock()
	if hasPrevious && previous.Stall.GetDid() != in.Stall {
		if e := a.store.put("connections", role+":"+previous.Stall.GetDid(), role, previous); e != nil {
			return e
		}
	}
	c := MarketConnection{Role: role, APIKey: key, Stall: proto.Clone(entity).(*hi.Entity)}
	if e = a.store.put("connections", role, role, c); e != nil {
		return e
	}
	a.connectionMu.Lock()
	if a.connections == nil {
		a.connections = map[string]MarketConnection{}
	}
	a.connections[role] = c
	a.connectionMu.Unlock()
	return nil
}

// Local session authorization precedes these routes. They only adapt the existing Club Agent.List.
func (a *App) serveConnection(w http.ResponseWriter, r *http.Request, role, action string) error {
	if action == "connection" {
		if r.Method == "POST" {
			var in ConnectionInput
			if e := body(r, &in); e != nil {
				return errors.New("连接配置格式无效")
			}
			if e := a.saveConnection(r.Context(), role, in); e != nil {
				return e
			}
		}
		send(w, a.connectionView(role))
		return nil
	}
	if r.Method != "POST" {
		return errors.New("请使用POST")
	}
	var in struct {
		APIKey string `json:"apiKey"`
		Page   int32  `json:"page"`
	}
	if e := body(r, &in); e != nil {
		return errors.New("机器人查询格式无效")
	}
	key := strings.TrimSpace(in.APIKey)
	if key == "" {
		key = a.operator(role).APIKey
	}
	if in.Page < 1 {
		in.Page = 1
	}
	if in.Page > 500 {
		return errors.New("页码超出范围")
	}
	list, e := a.ownedRobots(r.Context(), key, nil, in.Page)
	if e != nil {
		return e
	}
	robots := []json.RawMessage{}
	for _, robot := range list.Agents {
		if robot.Base.GetType() == "robot" {
			robots = append(robots, wire(robot.Base))
		}
	}
	send(w, map[string]any{"robots": robots, "page": in.Page, "hasMore": len(list.Agents) == 20})
	return nil
}
