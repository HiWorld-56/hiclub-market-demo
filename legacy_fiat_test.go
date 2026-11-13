package main

import (
	"encoding/json"
	"errors"
	"fmt"
	"time"
)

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
