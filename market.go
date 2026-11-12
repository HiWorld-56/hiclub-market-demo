package main

import (
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"strings"
	"time"

	pb "github.com/HiWorld-56/hi-proto/go/hi/club"
	"google.golang.org/protobuf/encoding/protojson"
	"google.golang.org/protobuf/proto"
)

type MarketError struct {
	Code    int
	Message string
}

func (e *MarketError) Error() string { return fmt.Sprintf("市场拒绝(%d): %s", e.Code, e.Message) }

type Market interface {
	Call(context.Context, string, string, proto.Message, proto.Message) error
}
type HTTPMarket struct {
	base string
	http *http.Client
}

func newMarket(c Config) (*HTTPMarket, error) {
	pool, e := x509.SystemCertPool()
	if e != nil {
		return nil, e
	}
	if c.CAFile != "" {
		b, e := os.ReadFile(c.CAFile)
		if e != nil {
			return nil, e
		}
		if !pool.AppendCertsFromPEM(b) {
			return nil, errors.New("CA无效")
		}
	}
	return &HTTPMarket{c.MarketURL, &http.Client{Timeout: 25 * time.Second, Transport: &http.Transport{TLSClientConfig: &tls.Config{RootCAs: pool, MinVersion: tls.VersionTLS12}}, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("拒绝接口重定向") }}}, nil
}
func (m *HTTPMarket) Call(ctx context.Context, key, path string, in, out proto.Message) error {
	b, e := protojson.Marshal(in)
	if e != nil {
		return e
	}
	method := "POST"
	var body io.Reader = strings.NewReader(string(b))
	if path == "base/list_coins" {
		method = "GET"
		body = nil
	}
	r, e := http.NewRequestWithContext(ctx, method, m.base+"/api/v1/"+path, body)
	if e != nil {
		return e
	}
	r.Header.Set("Content-Type", "application/json")
	if key != "" {
		r.Header.Set("Grpc-Metadata-ApiKey", key)
	}
	resp, e := m.http.Do(r)
	if e != nil {
		return fmt.Errorf("市场请求未完成，请查询原订单后重试: %w", e)
	}
	defer resp.Body.Close()
	data, e := io.ReadAll(io.LimitReader(resp.Body, 8<<20))
	if e != nil {
		return e
	}
	var env struct {
		Code    int             `json:"code"`
		Message string          `json:"message"`
		Data    json.RawMessage `json:"data"`
	}
	if e = json.Unmarshal(data, &env); e != nil {
		return fmt.Errorf("市场响应无效 HTTP%d", resp.StatusCode)
	}
	if env.Code != 0 {
		return &MarketError{env.Code, env.Message}
	}
	if resp.StatusCode != 200 || len(env.Data) == 0 {
		return fmt.Errorf("市场响应不完整 HTTP%d", resp.StatusCode)
	}
	return protojson.Unmarshal(env.Data, out)
}
func wire(m proto.Message) json.RawMessage {
	if m == nil {
		return json.RawMessage("null")
	}
	b, e := protojson.Marshal(m)
	if e != nil {
		panic(e)
	}
	return b
}
func encode(m proto.Message) []byte {
	b, e := proto.Marshal(m)
	if e != nil {
		panic(e)
	}
	return b
}
func decode(b []byte, m proto.Message) error {
	if len(b) == 0 {
		return errors.New("原协议对象缺失")
	}
	return proto.Unmarshal(b, m)
}
func (a *App) getOrder(ctx context.Context, key, id string) (*pb.ProductPurchaseOrder, error) {
	o := &pb.ProductPurchaseOrder{}
	e := a.market.Call(ctx, key, "product_trade/get", &pb.ProductPurchaseQuery{Id: proto.String(id)}, o)
	return o, e
}
func (a *App) listing(ctx context.Context, key, id string) (*pb.ProductListing, error) {
	o := &pb.ProductListing{}
	e := a.market.Call(ctx, key, "product_market_directory/get_listing", &pb.GetProductListingReq{ProductId: proto.String(id)}, o)
	return o, e
}
