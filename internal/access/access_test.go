package access

import (
	"context"
	"path/filepath"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/store"
)

func open(t *testing.T) (*Log, *time.Time) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	l, now := New(db.SQL), time.Date(2026, 12, 25, 18, 0, 0, 0, time.UTC)
	l.now = func() time.Time { return now }
	return l, &now
}

func add(t *testing.T, l *Log, e Entry) {
	t.Helper()
	if err := l.Add(context.Background(), e); err != nil {
		t.Fatal(err)
	}
}

func list(t *testing.T, l *Log, f Filter) []Entry {
	t.Helper()
	out, err := l.List(context.Background(), f)
	if err != nil {
		t.Fatal(err)
	}
	return out
}

func TestOpeningAgainIsOneEntry(t *testing.T) {
	l, now := open(t)
	dana := Entry{PersonID: "p1", Person: "Dana", Via: "session", Address: "192.168.1.9", Action: ChatOpened, Target: "c1"}
	add(t, l, dana)
	add(t, l, dana)
	other := dana
	other.Target = "c2"
	add(t, l, other)
	del := dana
	del.Action = ChatDeleted
	add(t, l, del)
	add(t, l, del)
	if got := list(t, l, Filter{}); len(got) != 4 || got[0].Action != ChatDeleted || got[3].Target != "c1" || !got[3].At.Equal(*now) {
		t.Fatalf("entries: %+v", got)
	}
	*now = now.Add(Again)
	add(t, l, dana)
	if got := list(t, l, Filter{Action: ChatOpened, PersonID: "p1"}); len(got) != 3 {
		t.Fatalf("after a while: %+v", got)
	}
}

func TestListPages(t *testing.T) {
	l, _ := open(t)
	for range 5 {
		add(t, l, Entry{Action: SettingsChanged})
	}
	first := list(t, l, Filter{Limit: 2})
	rest := list(t, l, Filter{Limit: 9, Before: first[1].ID})
	if len(first) != 2 || len(rest) != 3 || rest[0].ID != first[1].ID-1 {
		t.Fatalf("%+v then %+v", first, rest)
	}
}

func TestEntriesAreNeverChangedAndGoWithAge(t *testing.T) {
	l, now := open(t)
	add(t, l, Entry{Action: SignedIn})
	if _, err := l.db.Exec(`UPDATE access_record SET person = 'x'`); err == nil {
		t.Error("an entry was changed")
	}
	*now = now.Add(48 * time.Hour)
	add(t, l, Entry{Action: SignedOut})
	if n, err := l.Sweep(context.Background(), now.Add(-24*time.Hour)); err != nil || n != 1 {
		t.Fatalf("swept %d: %v", n, err)
	}
	if got := list(t, l, Filter{}); len(got) != 1 || got[0].Action != SignedOut {
		t.Fatalf("left: %+v", got)
	}
}
