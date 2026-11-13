package main

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"
)

var version = "0.1.3-dev1"

type Operator struct {
	Username      string `json:"username"`
	Password      string `json:"password"`
	APIKey        string `json:"apiKey"`
	Stall         string `json:"stall"`
	CallbackToken string `json:"callbackToken,omitempty"`
}
type Config struct {
	Environment string              `json:"-"`
	Listen      string              `json:"listen"`
	PublicURL   string              `json:"publicUrl"`
	MarketURL   string              `json:"marketUrl"`
	Database    string              `json:"database"`
	CAFile      string              `json:"caFile"`
	Retail      Operator            `json:"retail"`
	Suppliers   map[string]Operator `json:"suppliers"`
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
	if c.Listen == "" || c.Database == "" || len(c.Suppliers) == 0 {
		return c, errors.New("配置缺少入口、数据库或摊位")
	}
	if e = c.validateEnvironment(); e != nil {
		return c, e
	}
	valid := func(o Operator) bool {
		return len(o.Password) >= 20 && o.Username != "" && ((o.APIKey == "" && o.Stall == "") || (len(o.APIKey) > 20 && o.Stall != ""))
	}
	if !valid(c.Retail) {
		return c, errors.New("零售操作凭据无效")
	}
	for id, o := range c.Suppliers {
		if !regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`).MatchString(id) || !valid(o) || len(o.CallbackToken) < 20 {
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

// The deployment host echo is authoritative; private endpoints must match it.
func (c *Config) validateEnvironment() error {
	switch c.MarketURL {
	case "https://hiclub-http-api.hi.lan":
		c.Environment = "dev"
		if c.PublicURL != "https://product-supplier.hi.lan/demo" {
			return errors.New("开发入口不匹配")
		}
	case "https://hiclub-http-api.mados.net":
		c.Environment = "prod"
		if c.PublicURL != "https://market-demo.mados.net/demo" {
			return errors.New("生产入口不匹配")
		}
	default:
		return errors.New("市场环境地址无效")
	}
	return nil
}
func (c Config) origin() string {
	u, e := url.Parse(c.PublicURL)
	if e != nil {
		return ""
	}
	return u.Scheme + "://" + u.Host
}
func verifyHostEnvironment(ctx context.Context, client *http.Client, endpoint, expected string) error {
	req, e := http.NewRequestWithContext(ctx, http.MethodGet, endpoint, nil)
	if e != nil {
		return e
	}
	resp, e := client.Do(req)
	if e != nil {
		return errors.New("无法核实部署宿主环境")
	}
	defer resp.Body.Close()
	b, e := io.ReadAll(io.LimitReader(resp.Body, 32))
	if e != nil || resp.StatusCode != http.StatusOK || strings.TrimSpace(string(b)) != expected {
		return errors.New("部署宿主与市场环境不一致")
	}
	return nil
}
func checkHost(c Config) error {
	ctx, cancel := context.WithTimeout(context.Background(), 4*time.Second)
	defer cancel()
	client := &http.Client{Timeout: 4 * time.Second, CheckRedirect: func(*http.Request, []*http.Request) error { return errors.New("环境探测拒绝重定向") }}
	return verifyHostEnvironment(ctx, client, "http://172.17.0.1:10088/whoami", c.Environment)
}
