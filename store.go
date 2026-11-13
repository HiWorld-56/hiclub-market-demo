package main

import (
	"crypto/cipher"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	_ "github.com/mattn/go-sqlite3"
	"os"
	"path/filepath"
	"time"
)

type Store struct {
	db     *sql.DB
	cipher cipher.AEAD
}

func openStore(path string) (*Store, error) {
	if e := os.MkdirAll(filepath.Dir(path), 0700); e != nil {
		return nil, e
	}
	db, e := sql.Open("sqlite3", path+"?_journal_mode=WAL&_busy_timeout=10000&_foreign_keys=on")
	if e != nil {
		return nil, e
	}
	db.SetMaxOpenConns(1)
	for _, t := range []string{"products", "catalog", "retail_orders", "supplier_jobs", "fiat_entries", "sessions", "operations", "connections"} {
		if _, e = db.Exec("CREATE TABLE IF NOT EXISTS " + t + " (id TEXT PRIMARY KEY, owner TEXT NOT NULL, payload BLOB NOT NULL, updated_at INTEGER NOT NULL)"); e != nil {
			db.Close()
			return nil, e
		}
	}
	if _, e = db.Exec("CREATE UNIQUE INDEX IF NOT EXISTS retail_order_business_id ON retail_orders(json_extract(payload,'$.id'))"); e != nil {
		db.Close()
		return nil, e
	}
	if e = os.Chmod(path, 0600); e != nil {
		db.Close()
		return nil, e
	}
	return &Store{db: db}, nil
}
func table(t string) string {
	switch t {
	case "products", "catalog", "retail_orders", "supplier_jobs", "fiat_entries", "sessions", "operations", "connections":
		return t
	}
	panic("invalid table")
}
func (s *Store) put(t, id, owner string, v any) error {
	b, e := json.Marshal(v)
	if e != nil {
		return e
	}
	if t == "connections" && s.cipher != nil {
		b, e = sealSecret(s.cipher, b, []byte(id))
		if e != nil {
			return e
		}
	}
	_, e = s.db.Exec("INSERT INTO "+table(t)+" (id,owner,payload,updated_at) VALUES(?,?,?,?) ON CONFLICT(id) DO UPDATE SET owner=excluded.owner,payload=excluded.payload,updated_at=excluded.updated_at", id, owner, b, time.Now().Unix())
	return e
}
func (s *Store) get(t, id string, out any) error {
	var b []byte
	e := s.db.QueryRow("SELECT payload FROM "+table(t)+" WHERE id=?", id).Scan(&b)
	if e != nil {
		return e
	}
	if t == "connections" && s.cipher != nil {
		b, e = openSecret(s.cipher, b, []byte(id))
		if e != nil {
			return e
		}
	}
	return json.Unmarshal(b, out)
}
func (s *Store) list(t, owner string, limit, offset int) ([]json.RawMessage, error) {
	if limit < 1 || limit > 100 {
		return nil, errors.New("每页数量须为1至100")
	}
	var rows *sql.Rows
	var e error
	query := "SELECT payload FROM " + table(t)
	args := []any{}
	if owner != "" {
		query += " WHERE owner=?"
		args = append(args, owner)
	}
	query += " ORDER BY updated_at DESC,id LIMIT ? OFFSET ?"
	args = append(args, limit, offset)
	rows, e = s.db.Query(query, args...)
	if e != nil {
		return nil, e
	}
	defer rows.Close()
	out := []json.RawMessage{}
	for rows.Next() {
		var b []byte
		if e = rows.Scan(&b); e != nil {
			return nil, e
		}
		out = append(out, json.RawMessage(b))
	}
	return out, rows.Err()
}

type FiatEntry struct {
	ID          string `json:"id"`
	Reference   string `json:"reference"`
	Direction   string `json:"direction"`
	Currency    string `json:"currency"`
	AmountCents int64  `json:"amountCents"`
	Simulated   bool   `json:"simulated"`
	CreatedAt   int64  `json:"createdAt"`
}

func (s *Store) fiat(owner, ref, direction string, cents int64) error {
	if cents <= 0 {
		return errors.New("法币金额须大于0")
	}
	id := owner + ":" + ref + ":" + direction
	f := FiatEntry{id, ref, direction, "CNY", cents, true, time.Now().Unix()}
	b, _ := json.Marshal(f)
	_, e := s.db.Exec("INSERT OR IGNORE INTO fiat_entries(id,owner,payload,updated_at) VALUES(?,?,?,?)", id, owner, b, time.Now().Unix())
	if e != nil {
		return e
	}
	var old FiatEntry
	if e = s.get("fiat_entries", id, &old); e != nil {
		return e
	}
	if old.AmountCents != cents || old.Direction != direction || !old.Simulated {
		return fmt.Errorf("模拟流水冲突: %s", ref)
	}
	return nil
}
