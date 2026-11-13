package main

import (
	"bytes"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"image"
	_ "image/jpeg"
	_ "image/png"
	"io"
	"mime"
	"net/http"
	"path"
	"strings"
	"time"
)

const portalLogoLimit = 2 << 20

type portalProfileInput struct {
	Name    string `json:"name"`
	Logo    string `json:"logo"`
	Enabled bool   `json:"enabled"`
}
type portalLogo struct {
	id          string
	contentType string
	data        []byte
}

func (p *Portal) readProfile(w http.ResponseWriter, r *http.Request, m Merchant) (portalProfileInput, *portalLogo, error) {
	in := portalProfileInput{Logo: m.Logo}
	media, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if media != "multipart/form-data" {
		e := body(r, &in)
		return in, nil, e
	}
	r.Body = http.MaxBytesReader(w, r.Body, portalLogoLimit+(64<<10))
	if e := r.ParseMultipartForm(portalLogoLimit); e != nil {
		return in, nil, errors.New("图片上传失败，请选择不超过2MB的PNG或JPG图片")
	}
	defer r.MultipartForm.RemoveAll()
	for name := range r.MultipartForm.Value {
		if name != "name" && name != "enabled" {
			return in, nil, errors.New("资料格式无效")
		}
	}
	for name, files := range r.MultipartForm.File {
		if name != "logo" || len(files) != 1 {
			return in, nil, errors.New("请选择一张Logo图片")
		}
	}
	in.Name = r.FormValue("name")
	in.Enabled = r.FormValue("enabled") == "on" || r.FormValue("enabled") == "true"
	f, _, e := r.FormFile("logo")
	if errors.Is(e, http.ErrMissingFile) {
		return in, nil, nil
	}
	if e != nil {
		return in, nil, e
	}
	defer f.Close()
	data, e := io.ReadAll(io.LimitReader(f, portalLogoLimit+1))
	if e != nil {
		return in, nil, e
	}
	if len(data) == 0 || len(data) > portalLogoLimit {
		return in, nil, errors.New("Logo图片不能超过2MB")
	}
	config, format, e := image.DecodeConfig(bytes.NewReader(data))
	if e != nil || (format != "png" && format != "jpeg") {
		return in, nil, errors.New("请选择有效的PNG或JPG图片")
	}
	if config.Width <= 0 || config.Height <= 0 || int64(config.Width)*int64(config.Height) > 8_000_000 {
		return in, nil, errors.New("Logo图片像素过大，请缩小后上传")
	}
	select {
	case p.imageSlots <- struct{}{}:
		defer func() { <-p.imageSlots }()
	case <-r.Context().Done():
		return in, nil, r.Context().Err()
	}
	if _, _, e = image.Decode(bytes.NewReader(data)); e != nil {
		return in, nil, errors.New("图片内容损坏，请重新选择")
	}
	sum := sha256.Sum256(data)
	logo := &portalLogo{id: hex.EncodeToString(sum[:]), data: data, contentType: "image/png"}
	ext := ".png"
	if format == "jpeg" {
		logo.contentType = "image/jpeg"
		ext = ".jpg"
	}
	in.Logo = p.cfg.PublicURL + "/assets/logos/" + m.ID + "/" + logo.id + ext
	return in, logo, nil
}
func (p *Portal) saveProfile(w http.ResponseWriter, r *http.Request, m Merchant, user PortalAccount) error {
	in, logo, e := p.readProfile(w, r, m)
	if e != nil {
		return e
	}
	in.Name = strings.TrimSpace(in.Name)
	if in.Name == "" || len([]rune(in.Name)) > 80 {
		return errors.New("请填写不超过80字的应用名称")
	}
	if in.Logo == "" {
		in.Logo = p.cfg.PublicURL + "/assets/logo.png"
	}
	if !safePortalURL(in.Logo) {
		return errors.New("Logo地址须为有效HTTPS地址")
	}
	if in.Enabled {
		a, done, err := p.runtime(m)
		if err != nil {
			return err
		}
		defer done()
		if !a.operator("retail").ready() {
			return errors.New("请先配置承销机器人")
		}
	}
	tx, e := p.db.BeginTx(r.Context(), nil)
	if e != nil {
		return e
	}
	defer tx.Rollback()
	if logo != nil {
		if _, e = tx.ExecContext(r.Context(), "INSERT INTO merchant_logos(merchant,id,content_type,content,created_at) VALUES(?,?,?,?,?) ON CONFLICT(merchant,id) DO NOTHING", m.ID, logo.id, logo.contentType, logo.data, time.Now().Unix()); e != nil {
			return e
		}
	}
	result, e := tx.ExecContext(r.Context(), "UPDATE merchants SET name=?,logo=?,enabled=? WHERE id=? AND owner=?", in.Name, in.Logo, in.Enabled, m.ID, user.ID)
	if e != nil {
		return e
	}
	n, e := result.RowsAffected()
	if e != nil {
		return e
	}
	if n != 1 {
		return errors.New("无权修改此应用")
	}
	if e = tx.Commit(); e != nil {
		return e
	}
	send(w, map[string]bool{"ok": true})
	return nil
}

// Logos are immutable public application assets. Keeping prior saved versions
// lets already registered robot entries keep loading their existing logo URL.
func (p *Portal) serveLogo(w http.ResponseWriter, r *http.Request, name string) error {
	parts := strings.Split(name, "/")
	if len(parts) != 3 || parts[0] != "logos" || !validUUID(parts[1]) {
		http.NotFound(w, r)
		return nil
	}
	id, ext := strings.TrimSuffix(parts[2], path.Ext(parts[2])), path.Ext(parts[2])
	raw, e := hex.DecodeString(id)
	if e != nil || len(raw) != 32 || (ext != ".png" && ext != ".jpg") {
		http.NotFound(w, r)
		return nil
	}
	var data []byte
	var contentType string
	var created int64
	e = p.db.QueryRowContext(r.Context(), "SELECT content,content_type,created_at FROM merchant_logos WHERE merchant=? AND id=?", parts[1], id).Scan(&data, &contentType, &created)
	if errors.Is(e, sql.ErrNoRows) {
		http.NotFound(w, r)
		return nil
	}
	if e != nil {
		return e
	}
	if (ext == ".png" && contentType != "image/png") || (ext == ".jpg" && contentType != "image/jpeg") {
		http.NotFound(w, r)
		return nil
	}
	w.Header().Set("Content-Type", contentType)
	w.Header().Set("Cache-Control", "public, max-age=31536000, immutable")
	w.Header().Set("ETag", `"`+id+`"`)
	http.ServeContent(w, r, parts[2], time.Unix(created, 0), bytes.NewReader(data))
	return nil
}
