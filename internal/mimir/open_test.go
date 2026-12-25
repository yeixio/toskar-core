package mimir

import (
	"context"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/outbound"
)

func TestDatabasesGoThroughTheGate(t *testing.T) {
	if err := outbound.Close(nil); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(outbound.Open)
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	for driver, dsn := range map[string]string{
		"pgx":   "postgres://me:secret@db.example.com:5432/x?connect_timeout=2",
		"mysql": "me:secret@tcp(db.example.com:3306)/x",
	} {
		db, err := openDB(driver, dsn)
		if err != nil {
			t.Fatal(err)
		}
		if err := db.PingContext(ctx); !outbound.Is(err) {
			t.Errorf("%s: got %v, want the gate's refusal", driver, err)
		}
		db.Close()
	}
}
