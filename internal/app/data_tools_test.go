package app

import (
	"context"
	"github.com/yeixio/toskar-core/internal/turnopts"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/mimir"
	"github.com/yeixio/toskar-core/internal/store"
)

func TestDataToolsAnswerFromASpreadsheet(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	a := &App{Mimir: mimir.NewStore(db.SQL, filepath.Join(t.TempDir(), "knowledge"))}
	admin := auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: auth.OwnerID, Role: auth.RoleOwner}})
	if _, err := a.Mimir.Create(admin, mimir.CreateInput{Kind: mimir.KindText, Filename: "notes.txt", Text: "not data"}); err != nil {
		t.Fatal(err)
	}
	none, _ := (&dataSchemaTool{app: a}).Execute(admin, map[string]any{})
	if !strings.Contains(none["status"].(string), "No database or spreadsheet") {
		t.Fatalf("a text note isn't data: %v", none)
	}
	if _, err := a.Mimir.Create(admin, mimir.CreateInput{Kind: mimir.KindText, Filename: "Sales.csv", Text: "Customer,Amount\nAcme,10\nBolt,5\nAcme,7\n"}); err != nil {
		t.Fatal(err)
	}
	schema, err := (&dataSchemaTool{app: a}).Execute(admin, map[string]any{})
	if err != nil || schema["source"] != "Sales.csv" {
		t.Fatalf("the one source is picked: %v %v", schema, err)
	}
	if !strings.Contains(schema["status"].(string), "```choices") {
		t.Errorf("a written question offers its meanings as choices: %v", schema["status"])
	}
	if spokenSchema, _ := (&dataSchemaTool{app: a}).Execute(turnopts.WithSpoken(admin), map[string]any{}); strings.Contains(spokenSchema["status"].(string), "choices") {
		t.Errorf("a spoken question says its meanings: %v", spokenSchema["status"])
	}
	q := &dataQueryTool{app: a}
	got, err := q.Execute(admin, map[string]any{"source": "sales", "sql": "SELECT customer, SUM(amount) FROM sales GROUP BY customer ORDER BY 2 DESC"})
	if err != nil || got["error"] != nil {
		t.Fatalf("query: %v %v", got, err)
	}
	if rows := got["rows"].([][]string); len(rows) != 2 || rows[0][0] != "Acme" || rows[0][1] != "17" {
		t.Fatalf("rows %v", got["rows"])
	}
	if !strings.Contains(got["status"].(string), "chart code block") {
		t.Errorf("rows that compare groups can be a chart: %v", got["status"])
	}
	if !strings.Contains(got["status"].(string), "sql code block") {
		t.Errorf("a written answer shows the query: %v", got["status"])
	}
	spoken, _ := q.Execute(turnopts.WithSpoken(admin), map[string]any{"source": "sales", "sql": "SELECT COUNT(*) FROM sales"})
	if st := spoken["status"].(string); !strings.Contains(st, "spoken") || strings.Contains(st, "code block") {
		t.Errorf("a spoken answer doesn't read the query out: %v", st)
	}
	if bad, _ := q.Execute(admin, map[string]any{"sql": "DELETE FROM sales"}); bad["error"] == nil {
		t.Fatalf("a DELETE ran: %v", bad)
	}
	if _, err := (&dataRememberTool{app: a}).Execute(admin, map[string]any{"term": "big customer", "meaning": "SUM(amount) > 10"}); err != nil {
		t.Fatal(err)
	}
	again, _ := (&dataSchemaTool{app: a}).Execute(admin, map[string]any{})
	if again["meanings"] == nil {
		t.Fatalf("the saved meaning comes back: %v", again)
	}
	guest := auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "g", Role: auth.RoleMember, PortalID: "p"}})
	if out, _ := q.Execute(guest, map[string]any{"sql": "SELECT 1"}); out["rows"] != nil {
		t.Fatalf("a portal guest reads no data: %v", out)
	}
	member := auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "m", Role: auth.RoleMember}})
	if out, _ := q.Execute(member, map[string]any{"sql": "SELECT 1"}); out["rows"] != nil {
		t.Fatalf("a Member without a profile's sources reads none: %v", out)
	}
}
