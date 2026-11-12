package main

import (
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"os"
	"strings"
)

const version = "0.1.0-dev1"

type Operator struct {
	Username      string `json:"username"`
	Password      string `json:"password"`
	APIKey        string `json:"apiKey"`
	Stall         string `json:"stall"`
	CallbackToken string `json:"callbackToken,omitempty"`
}
type Config struct {
	Listen    string              `json:"listen"`
	PublicURL string              `json:"publicUrl"`
	MarketURL string              `json:"marketUrl"`
	Database  string              `json:"database"`
	CAFile    string              `json:"caFile"`
	Retail    Operator            `json:"retail"`
	Suppliers map[string]Operator `json:"suppliers"`
}

func loadConfig(path string) (Config, error) {
	var c Config
	b, e := os.ReadFile(path)
	if e != nil {
		return c, e
	}
	e = json.Unmarshal(b, &c)
	if e != nil {
		return c, e
	}
	if c.Listen == "" || c.Database == "" || c.Retail.Stall == "" || len(c.Suppliers) == 0 {
		return c, errors.New("配置缺少入口、数据库或摊位")
	}
	if c.MarketURL != "https://hiclub-http-api.hi.lan" || !strings.HasPrefix(c.PublicURL, "https://product-supplier.hi.lan/demo") {
		return c, errors.New("Demo只接明确的开发环境")
	}
	valid := func(o Operator) bool {
		return len(o.Password) >= 20 && len(o.APIKey) > 20 && o.Stall != "" && o.Username != ""
	}
	if !valid(c.Retail) {
		return c, errors.New("零售操作凭据无效")
	}
	for id, o := range c.Suppliers {
		if id == "" || !valid(o) || len(o.CallbackToken) < 20 {
			return c, errors.New("供应链配置无效")
		}
	}
	return c, nil
}
func newID() string {
	var b [16]byte
	if _, e := rand.Read(b[:]); e != nil {
		panic(e)
	}
	b[6] = b[6]&15 | 64
	b[8] = b[8]&63 | 128
	s := hex.EncodeToString(b[:])
	return s[:8] + "-" + s[8:12] + "-" + s[12:16] + "-" + s[16:20] + "-" + s[20:]
}
