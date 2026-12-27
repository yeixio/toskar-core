package private

import (
	"bytes"
	"context"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

func privateStore(t *testing.T) (s *Store, dir string) {
	t.Helper()
	dir = t.TempDir()
	db, err := store.Open(filepath.Join(dir, "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	for _, id := range []string{"sam", "maya"} {
		if _, err := db.SQL.Exec(`INSERT INTO people (id, name, role, created_at) VALUES (?, ?, 'admin', '2026-01-01T00:00:00Z')`, id, id); err != nil {
			t.Fatal(err)
		}
	}
	s = NewStore(db.SQL, auth.NewSecretStore(dir))
	t.Cleanup(s.Close)
	return s, dir
}

func as(id string) context.Context {
	return auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: id, Role: auth.RoleAdmin}, Via: auth.ViaSession})
}

func note(title, text string) contracts.PrivateItemInput {
	return contracts.PrivateItemInput{Kind: contracts.PrivateNote, Title: title, Text: text}
}

func keep(t *testing.T, s *Store, ctx context.Context, in contracts.PrivateItemInput) contracts.PrivateItem {
	t.Helper()
	item, err := s.Create(ctx, in)
	if err != nil {
		t.Fatal(err)
	}
	return item
}

// Nothing of an item can be read in the data folder's database, with or
// without a passphrase.
func TestItemsAreNotReadableOnDisk(t *testing.T) {
	s, dir := privateStore(t)
	sam := as("sam")
	keep(t, s, sam, note("Garage door", "The code is zebra-4417."))
	if _, err := s.SetPassphrase(sam, "a long passphrase"); err != nil {
		t.Fatal(err)
	}
	keep(t, s, sam, contracts.PrivateItemInput{Kind: contracts.PrivateChecklist, Title: "Presents", Tags: []string{"birthdays"}, Entries: []contracts.PrivateEntry{{Text: "telescope for Maya"}}})
	files, _ := filepath.Glob(filepath.Join(dir, "test.db*"))
	for _, f := range files {
		data, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		for _, secret := range []string{"Garage", "zebra", "Presents", "telescope", "birthdays", "checklist", "a long passphrase"} {
			if bytes.Contains(data, []byte(secret)) {
				t.Errorf("%s has %q in it", filepath.Base(f), secret)
			}
		}
	}
	if len(files) == 0 {
		t.Fatal("no database file to look in")
	}
}

// An Admin reaches their own items only, and Toskar's own work, a Visitor,
// and a portal's guest none.
func TestItemsAreOnePersons(t *testing.T) {
	s, _ := privateStore(t)
	item := keep(t, s, as("sam"), note("Mine", ""))
	maya := as("maya")
	if got, err := s.List(maya, ""); err != nil || len(got) != 0 {
		t.Errorf("Maya lists %v, %v", got, err)
	}
	if _, err := s.Get(maya, item.ID); !errors.Is(err, ErrNotFound) {
		t.Errorf("Maya reads it: %v", err)
	}
	if _, err := s.Update(maya, item.ID, note("Hers", "")); !errors.Is(err, ErrNotFound) {
		t.Errorf("Maya changes it: %v", err)
	}
	if n, err := s.Delete(maya, item.ID); err != nil || n != 0 {
		t.Errorf("Maya deletes %d, %v", n, err)
	}
	for name, ctx := range map[string]context.Context{
		"the system": auth.WithSystem(context.Background()),
		"a Visitor":  auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "sam", Role: auth.RoleVisitor}, Via: auth.ViaSession}),
		"a guest":    auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "sam", Role: auth.RoleAdmin, PortalID: "shop"}, Via: auth.ViaSession}),
	} {
		if _, err := s.List(ctx, ""); !errors.Is(err, ErrNoOne) {
			t.Errorf("%s lists: %v", name, err)
		}
	}
}

// A row moved to another person or item doesn't open there.
func TestSealedItemsStayWhereTheyAre(t *testing.T) {
	s, _ := privateStore(t)
	sam := as("sam")
	a, b := keep(t, s, sam, note("A", "")), keep(t, s, sam, note("B", ""))
	if _, err := s.db.Exec(`UPDATE private_items SET sealed = (SELECT sealed FROM private_items WHERE id = ?) WHERE id = ?`, a.ID, b.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := s.Get(sam, b.ID); !errors.Is(err, errSealed) {
		t.Errorf("a swapped item opens: %v", err)
	}
}

func TestPassphraseLocksItems(t *testing.T) {
	s, _ := privateStore(t)
	now := time.Now()
	s.now = func() time.Time { return now }
	sam := as("sam")
	keep(t, s, sam, note("Mine", ""))
	if _, err := s.SetPassphrase(sam, "short"); !errors.Is(err, ErrPassphrase) {
		t.Errorf("a short passphrase: %v", err)
	}
	recovery, err := s.SetPassphrase(sam, "a long passphrase")
	if err != nil {
		t.Fatal(err)
	}
	reads := func(when string, want error) {
		t.Helper()
		if _, err := s.List(sam, ""); !errors.Is(err, want) {
			t.Errorf("%s: %v, want %v", when, err, want)
		}
		if st, err := s.Status(sam); err != nil || !st.Passphrase || st.Locked != (want != nil) {
			t.Errorf("%s: status %+v, %v", when, st, err)
		}
	}
	reads("just set", nil)
	now = now.Add(IdleLock - time.Second)
	reads("used in time", nil)
	now = now.Add(IdleLock)
	reads("left alone", ErrLocked)
	if _, err := s.Create(sam, note("More", "")); !errors.Is(err, ErrLocked) {
		t.Errorf("adding while locked: %v", err)
	}
	if err := s.RemovePassphrase(sam); !errors.Is(err, ErrLocked) {
		t.Errorf("removing the passphrase while locked: %v", err)
	}
	if err := s.Unlock(sam, "the wrong passphrase"); !errors.Is(err, ErrWrong) {
		t.Errorf("a wrong passphrase: %v", err)
	}
	if err := s.Unlock(sam, "a long passphrase"); err != nil {
		t.Fatal(err)
	}
	reads("unlocked", nil)
	if err := s.Lock(sam); err != nil {
		t.Fatal(err)
	}
	reads("locked by hand", ErrLocked)
	// Typed from paper: lowercase, with spaces.
	if err := s.Unlock(sam, " "+string(bytes.ReplaceAll(bytes.ToLower([]byte(recovery)), []byte("-"), []byte(" ")))); err != nil {
		t.Errorf("the recovery code %q: %v", recovery, err)
	}
	// A new passphrase ends the old one and its recovery code.
	if _, err := s.SetPassphrase(sam, "another passphrase"); err != nil {
		t.Fatal(err)
	}
	for _, old := range []string{"a long passphrase", recovery} {
		if err := s.Unlock(sam, old); !errors.Is(err, ErrWrong) {
			t.Errorf("the old %q still opens: %v", old, err)
		}
	}
	if err := s.RemovePassphrase(sam); err != nil {
		t.Fatal(err)
	}
	if got, err := s.List(sam, ""); err != nil || len(got) != 1 {
		t.Errorf("without a passphrase: %v, %v", got, err)
	}
}

func TestGuessingStops(t *testing.T) {
	s, _ := privateStore(t)
	sam := as("sam")
	if _, err := s.SetPassphrase(sam, "a long passphrase"); err != nil {
		t.Fatal(err)
	}
	for range 5 {
		if err := s.Unlock(sam, "wrong"); !errors.Is(err, ErrWrong) {
			t.Fatal(err)
		}
	}
	if err := s.Unlock(sam, "a long passphrase"); !errors.Is(err, ErrTooMany) {
		t.Errorf("a sixth try: %v", err)
	}
	// Someone who has lost both can still start over, with nothing left.
	if err := s.StartOver(sam); err != nil {
		t.Fatal(err)
	}
	if st, err := s.Status(sam); err != nil || st.Passphrase {
		t.Errorf("after starting over: %+v, %v", st, err)
	}
}

func TestItemsChange(t *testing.T) {
	s, _ := privateStore(t)
	now := time.Now()
	s.now = func() time.Time { now = now.Add(time.Second); return now }
	sam := as("sam")
	list := contracts.PrivateItemInput{Kind: contracts.PrivateChecklist, Title: " Packing ", Entries: []contracts.PrivateEntry{{Text: "tent"}, {Text: " "}, {Text: "stove", Done: true}}}
	packing := keep(t, s, sam, list)
	if packing.Title != "Packing" || len(packing.Entries) != 2 || !packing.Entries[1].Done {
		t.Fatalf("kept %+v", packing)
	}
	keep(t, s, sam, note("", "Call the plumber"))
	pinned := note("Wifi", "guest network")
	pinned.Pinned = true
	keep(t, s, sam, pinned)
	keep(t, s, sam, note("Last", ""))
	titles := func(words string) (out []string) {
		t.Helper()
		items, err := s.List(sam, words)
		if err != nil {
			t.Fatal(err)
		}
		for _, i := range items {
			out = append(out, i.Title)
		}
		return out
	}
	if got := titles(""); len(got) != 4 || got[0] != "Wifi" || got[1] != "Last" {
		t.Errorf("in order %q", got)
	}
	if got := titles("STOVE pack"); len(got) != 1 || got[0] != "Packing" {
		t.Errorf("found %q", got)
	}
	list.Title = "Camping"
	if got, err := s.Update(sam, packing.ID, list); err != nil || got.Title != "Camping" || !got.UpdatedAt.After(got.CreatedAt) {
		t.Errorf("changed to %+v, %v", got, err)
	}
	for name, bad := range map[string]contracts.PrivateItemInput{
		"empty": note(" ", ""), "unknown": {Kind: "recipe", Title: "x"}, "a note with entries": {Kind: contracts.PrivateNote, Entries: list.Entries},
	} {
		if _, err := s.Create(sam, bad); !errors.Is(err, ErrItem) {
			t.Errorf("%s item: %v", name, err)
		}
	}
	if n, err := s.Delete(sam, packing.ID, "none"); err != nil || n != 1 {
		t.Errorf("deleted %d, %v", n, err)
	}
	if _, err := s.db.Exec(`DELETE FROM people WHERE id = 'sam'`); err != nil {
		t.Fatal(err)
	}
	var left int
	if err := s.db.QueryRow(`SELECT (SELECT COUNT(*) FROM private_items) + (SELECT COUNT(*) FROM private_keys)`).Scan(&left); err != nil || left != 0 {
		t.Errorf("%d rows outlive their person, %v", left, err)
	}
}

// Tags are tidied and searched, and an app that doesn't know them keeps
// them as they are.
func TestTags(t *testing.T) {
	s, _ := privateStore(t)
	sam := as("sam")
	in := note("Garage door", "The code changes monthly.")
	in.Tags = []string{" #House ", "house", "", "Spring  2027"}
	item := keep(t, s, sam, in)
	if want := []string{"House", "Spring 2027"}; !slices.Equal(item.Tags, want) {
		t.Fatalf("tags = %q, want %q", item.Tags, want)
	}
	if found, err := s.List(sam, "spring garage"); err != nil || len(found) != 1 {
		t.Fatalf("found %+v, %v", found, err)
	}
	old := note("Garage door", "4417")
	if item, _ = s.Update(sam, item.ID, old); len(item.Tags) != 2 || item.Text != "4417" {
		t.Fatalf("an app without tags left %+v", item)
	}
	old.Tags = []string{}
	if item, _ = s.Update(sam, item.ID, old); item.Tags == nil || len(item.Tags) != 0 {
		t.Fatalf("tags = %#v, want none", item.Tags)
	}
	if _, err := s.Update(sam, "gone", note("a", "b")); !errors.Is(err, ErrNotFound) {
		t.Fatalf("a missing item gave %v", err)
	}
	for _, tags := range [][]string{strings.Split("abcdefghijk", ""), {strings.Repeat("é", MaxTagRunes+1)}} {
		in.Tags = tags
		if _, err := s.Create(sam, in); !errors.Is(err, ErrTags) {
			t.Errorf("%q: %v", tags, err)
		}
	}
	in.Tags = []string{strings.Repeat("é", MaxTagRunes)}
	keep(t, s, sam, in)
}

// A table's rows are tidied, searched, and capped, and an app that doesn't
// know tables keeps them as they are.
func TestTables(t *testing.T) {
	s, _ := privateStore(t)
	sam := as("sam")
	in := contracts.PrivateItemInput{Kind: contracts.PrivateTable, Rows: [][]string{
		{" Date ", "", "Work", "", ""},
		{"Mar 4", "", "Oil\nchange", "61,200"},
		{"", " ", ""},
		{"Jul 19"},
	}}
	item := keep(t, s, sam, in)
	want := [][]string{{"Date", "Work", ""}, {"Mar 4", "Oil change", "61,200"}, {"Jul 19", "", ""}}
	if !reflect.DeepEqual(item.Rows, want) {
		t.Fatalf("rows = %q, want %q", item.Rows, want)
	}
	if found, err := s.List(sam, "oil 61,200"); err != nil || len(found) != 1 {
		t.Fatalf("found %+v, %v", found, err)
	}
	item, err := s.Update(sam, item.ID, contracts.PrivateItemInput{Kind: contracts.PrivateTable, Pinned: true})
	if err != nil || !item.Pinned || !reflect.DeepEqual(item.Rows, want) {
		t.Fatalf("an app without tables left %+v, %v", item, err)
	}
	table := func(rows, columns int, cell string) contracts.PrivateItemInput {
		in := contracts.PrivateItemInput{Kind: contracts.PrivateTable}
		for range rows {
			in.Rows = append(in.Rows, slices.Repeat([]string{cell}, columns))
		}
		return in
	}
	keep(t, s, sam, table(MaxRows, 1, "x"))
	keep(t, s, sam, table(2, MaxColumns, strings.Repeat("é", MaxCellRunes)))
	for name, bad := range map[string]struct {
		in   contracts.PrivateItemInput
		want error
	}{
		"too many rows":        {table(MaxRows+1, 1, "x"), ErrTable},
		"too many columns":     {table(2, MaxColumns+1, "x"), ErrTable},
		"too long a cell":      {table(2, 2, strings.Repeat("é", MaxCellRunes+1)), ErrTable},
		"empty":                {table(3, 3, " "), ErrItem},
		"a table with entries": {contracts.PrivateItemInput{Kind: contracts.PrivateTable, Title: "x", Entries: []contracts.PrivateEntry{{Text: "y"}}}, ErrItem},
		"a note with rows":     {contracts.PrivateItemInput{Kind: contracts.PrivateNote, Title: "x", Rows: [][]string{{"y"}}}, ErrItem},
	} {
		if _, err := s.Create(sam, bad.in); !errors.Is(err, bad.want) {
			t.Errorf("%s: %v, want %v", name, err, bad.want)
		}
	}
}
