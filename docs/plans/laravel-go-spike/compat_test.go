package compat

import (
	"context"
	"encoding/json"
	"os"
	"strings"
	"testing"

	"go.laravel.com/crypt"
	"go.laravel.com/db"
	"go.laravel.com/db/mysql"
	"go.laravel.com/db/postgres"
	"go.laravel.com/hash"
)

func sample(t *testing.T) (map[string]string, string) {
	raw, err := os.ReadFile("../php.json")
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]string
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	key, _ := os.ReadFile("../key.txt")
	return m, strings.TrimSpace(string(key))
}

func TestCryptReadsPHPPayloads(t *testing.T) {
	m, key := sample(t)
	e, err := crypt.New(key, crypt.AES256CBC)
	if err != nil {
		t.Fatal(err)
	}
	for name, want := range map[string]string{"str": "senha-ção-123", "cast": "senha-cast"} {
		got, err := e.DecryptString(m[name])
		if err != nil || got != want {
			t.Errorf("%s: got %q err %v", name, got, err)
		}
	}
	got, err := e.DecryptString(m["ser"])
	t.Logf("php serialize() payload decrypts to %q err=%v", got, err)
}

func TestBcrypt(t *testing.T) {
	m, _ := sample(t)
	if !hash.Check("abc123", m["bcrypt"]) || hash.Check("nope", m["bcrypt"]) {
		t.Error("bcrypt mismatch")
	}
}

func TestToSQLOffline(t *testing.T) {
	m, _ := sample(t)
	for name, c := range map[string]struct {
		url string
		d   db.Driver
	}{
		"mysql": {"mysql://u:p@127.0.0.1:1/x", mysql.Driver},
		"pgsql": {"postgres://u:p@127.0.0.1:1/x", postgres.Driver},
	} {
		conn, err := db.Open(db.Config{URL: c.url}, c.d)
		if err != nil {
			t.Fatal(err)
		}
		ctx := conn.Context(context.Background())
		sql, args, err := db.Table("orders as t0").
			LeftJoin("customers as t1", "t0.customer_id", "=", "t1.id").
			SelectRaw("sum(t0.total) as m0").Select("t1.name as d0").
			WhereEq("t0.status", "paid").GroupBy("t1.name").OrderByDesc("m0").Limit(10).ToSQL(ctx)
		t.Logf("%s go : %s | %v | %v", name, sql, args, err)
		t.Logf("%s php: %s", name, m[name])
		t.Logf("%s igual=%v", name, strings.ReplaceAll(sql, "$1", "?") == m[name])
	}
}
