package mimir

import (
	"context"
	"database/sql"
	"fmt"
	"path/filepath"
	"strings"
	"testing"
)

const orders = "Customer,Region,Amount,Zip\nAcme,West,1200.50,02134\nBolt,East,300,10001\nAcme,West,99.50,02134\n"

func TestSpreadsheetAnswersSQL(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	src, err := s.Create(ctx, CreateInput{Kind: KindText, Filename: "Q3 orders.csv", Text: orders})
	if err != nil {
		t.Fatal(err)
	}
	if !Queryable(src) {
		t.Fatal("a CSV source is queryable")
	}
	c, err := s.OpenData(ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	tables, err := c.Schema(ctx)
	if err != nil || len(tables) != 1 || tables[0].Name != "q3_orders" || strings.Join(tables[0].Columns, ",") != "customer,region,amount,zip" {
		t.Fatalf("schema %+v %v", tables, err)
	}
	res, err := c.Query(ctx, `SELECT customer, SUM(amount) AS total FROM q3_orders GROUP BY customer ORDER BY total DESC`, 0)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Rows) != 2 || res.Rows[0][0] != "Acme" || res.Rows[0][1] != "1300" {
		t.Fatalf("sum by customer %+v", res.Rows)
	}
	if res, _ := c.Query(ctx, `SELECT zip FROM q3_orders LIMIT 1`, 0); res.Rows[0][0] != "02134" {
		t.Fatalf("a ZIP code keeps its zero: %+v", res.Rows)
	}
	for _, bad := range []string{"DELETE FROM q3_orders", "SELECT 1; DROP TABLE q3_orders", "UPDATE q3_orders SET amount = 0"} {
		if _, err := c.Query(ctx, bad, 0); err == nil {
			t.Errorf("%q ran", bad)
		}
	}
}

func TestDatabaseSourceIsReadOnly(t *testing.T) {
	s := newTestStore(t)
	ctx := context.Background()
	path := filepath.Join(t.TempDir(), "shop.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, q := range []string{"CREATE TABLE customers (id INTEGER, name TEXT, status INTEGER)", "INSERT INTO customers VALUES (1,'Acme',3),(2,'Bolt',1)"} {
		if _, err := db.Exec(q); err != nil {
			t.Fatal(err)
		}
	}
	db.Close()
	src, err := s.Create(ctx, CreateInput{Name: "Shop", Kind: KindDatabase, Remote: &RemoteInput{Driver: DriverSQLite, Database: path, Query: "SELECT name FROM customers"}})
	if err != nil {
		t.Fatal(err)
	}
	c, err := s.OpenData(ctx, src.ID)
	if err != nil {
		t.Fatal(err)
	}
	defer c.Close()
	tables, _ := c.Schema(ctx)
	if len(tables) != 1 || len(tables[0].Sample) != 2 {
		t.Fatalf("schema %+v", tables)
	}
	res, err := c.Query(ctx, "SELECT COUNT(*) FROM customers WHERE status = 3", 0)
	if err != nil || res.Rows[0][0] != "1" {
		t.Fatalf("count %+v %v", res, err)
	}
	if _, err := c.Query(ctx, "WITH x AS (SELECT 1) DELETE FROM customers", 0); err == nil {
		t.Error("a write inside WITH ran")
	}

	if _, err := s.Remember(ctx, src.ID, "active customer", "status = 3"); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Remember(ctx, src.ID, "active customer", "status IN (3, 4)"); err != nil {
		t.Fatal(err)
	}
	got, _ := s.Meanings(ctx, src.ID)
	if len(got) != 1 || got[0].Meaning != "status IN (3, 4)" {
		t.Fatalf("meanings %+v", got)
	}

	// What it meant before is kept, newest first, and survives forgetting (#1587).
	if _, err := s.Remember(ctx, src.ID, "active customer", "status IN (3, 4)"); err != nil {
		t.Fatal(err)
	}
	if err := s.Forget(ctx, src.ID, got[0].ID); err != nil {
		t.Fatal(err)
	}
	versions, err := s.MeaningVersions(ctx, src.ID, "active customer")
	if err != nil || len(versions) != 2 || !versions[0].Forgotten || versions[0].Meaning != "status IN (3, 4)" || versions[1].Meaning != "status = 3" {
		t.Fatalf("versions %+v %v", versions, err)
	}
	for i := 0; i < maxMeaningVersions+5; i++ {
		if _, err := s.Remember(ctx, src.ID, "active customer", fmt.Sprintf("status = %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	if versions, _ = s.MeaningVersions(ctx, src.ID, "active customer"); len(versions) != maxMeaningVersions {
		t.Errorf("kept %d versions", len(versions))
	}
}
