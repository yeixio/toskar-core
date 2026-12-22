package store

import (
	"path/filepath"
	"strings"
	"testing"
)

func TestMigrationVersionsAreUnique(t *testing.T) {
	entries, err := migrationFS.ReadDir("migrations")
	if err != nil {
		t.Fatal(err)
	}
	var names []string
	for _, e := range entries {
		names = append(names, e.Name())
	}
	if err := checkVersions(names); err != nil {
		t.Fatal(err)
	}
	err = checkVersions([]string{"016_a.sql", "017_connections.sql", "017_knowledge_vectors.sql"})
	if err == nil || !strings.Contains(err.Error(), "share version 17") {
		t.Fatalf("duplicate versions: %v", err)
	}
}

// An automation a device starts loses the hourly schedule nobody asked for;
// others, such as an hourly one with no trigger, keep theirs (#1508).
func TestDeviceAutomationsLoseTheirHourlySchedule(t *testing.T) {
	db, err := Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	hourly := `{"kind":"interval","time_zone":"UTC","every_seconds":3600}`
	for id, trigger := range map[string]any{
		"door": `{"kind":"device","connector":"reolink","device":"doorbell"}`,
		"page": `{"kind":"page","url":"https://example.com"}`,
		"none": nil,
	} {
		if _, err := db.SQL.Exec(`INSERT INTO automations (id, name, enabled, schedule_json, time_zone, prompt, tools_json, notification_json, created_at, updated_at, next_run_at, trigger_json)
			VALUES (?, ?, 1, ?, 'UTC', 'x', '[]', '{}', '2026-12-01T00:00:00Z', '2026-12-01T00:00:00Z', '2026-12-01T01:00:00Z', ?)`, id, id, hourly, trigger); err != nil {
			t.Fatal(err)
		}
	}
	sql, err := migrationFS.ReadFile("migrations/088_animal_alerts.sql")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.SQL.Exec(string(sql[strings.Index(string(sql), "UPDATE"):])); err != nil {
		t.Fatal(err)
	}
	for id, want := range map[string]string{"door": `{"kind":"manual","time_zone":"UTC"}`, "page": hourly, "none": hourly} {
		var got string
		if err := db.SQL.QueryRow(`SELECT schedule_json FROM automations WHERE id = ?`, id).Scan(&got); err != nil || got != want {
			t.Errorf("%s: %s, %v", id, got, err)
		}
	}
}
