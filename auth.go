package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"net/http"
	"strings"
	"time"
)

type Session struct {
	Role    string `json:"role"`
	Expires int64  `json:"expires"`
}

func constantEqual(a, b string) bool {
	x := sha256.Sum256([]byte(a))
	y := sha256.Sum256([]byte(b))
	return subtle.ConstantTimeCompare(x[:], y[:]) == 1
}
func cookieName(role string) string { return "market_demo_" + strings.ReplaceAll(role, ":", "_") }

// portalPrincipal只由同进程已认证的经营者/店铺消费者入口创建，不读取请求头。
type portalPrincipal struct{ Role, Subject string }
type portalPrincipalKey struct{}

func withPortalPrincipal(r *http.Request, role, subject string) *http.Request {
	return r.WithContext(context.WithValue(r.Context(), portalPrincipalKey{}, portalPrincipal{role, subject}))
}
func (a *App) session(r *http.Request, role string) (string, error) {
	if p, ok := r.Context().Value(portalPrincipalKey{}).(portalPrincipal); ok && p.Role == role && p.Subject != "" {
		return p.Subject, nil
	}
	c, e := r.Cookie(cookieName(role))
	if e != nil {
		return "", errors.New("请先登录")
	}
	var s Session
	if e = a.store.get("sessions", fingerprint([]byte(c.Value)), &s); e != nil || s.Role != role || s.Expires < time.Now().Unix() {
		return "", errors.New("会话已过期，请重新登录")
	}
	return c.Value, nil
}
func (a *App) newSession(w http.ResponseWriter, role string) (string, error) {
	token := newID() + newID()
	expires := time.Now().Add(7 * 24 * time.Hour)
	if e := a.store.put("sessions", fingerprint([]byte(token)), role, Session{role, expires.Unix()}); e != nil {
		return "", e
	}
	http.SetCookie(w, &http.Cookie{Name: cookieName(role), Value: token, Path: "/demo", HttpOnly: true, Secure: true, SameSite: http.SameSiteStrictMode, Expires: expires})
	return token, nil
}
func (a *App) login(w http.ResponseWriter, r *http.Request) error {
	var in struct {
		Role     string `json:"role"`
		Username string `json:"username"`
		Password string `json:"password"`
	}
	if e := body(r, &in); e != nil {
		return e
	}
	var cfg Operator
	if in.Role == "retail" {
		cfg = a.cfg.Retail
	} else if strings.HasPrefix(in.Role, "supplier:") {
		cfg = a.cfg.Suppliers[strings.TrimPrefix(in.Role, "supplier:")]
	} else {
		return errors.New("登录角色无效")
	}
	if cfg.Username == "" || !constantEqual(cfg.Username, in.Username) || !constantEqual(cfg.Password, in.Password) {
		return errors.New("账号或密码错误")
	}
	if _, e := a.newSession(w, in.Role); e != nil {
		return e
	}
	send(w, map[string]any{"role": in.Role})
	return nil
}
