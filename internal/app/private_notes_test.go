package app

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/runlog"
	"github.com/yeixio/toskar-core/internal/turnopts"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// "Add milk to my private packing list" is done without a model, and the
// chat keeps nothing it says (#453).
func TestPrivateNotesInChat(t *testing.T) {
	p := newProjectTurns(t)
	if _, err := p.DB.SQL.Exec(`INSERT INTO people (id, name, role) VALUES ('kim', 'Kim', 'member'), ('gus', 'Gus', 'visitor')`); err != nil {
		t.Fatal(err)
	}
	as := func(id string, role auth.Role) context.Context {
		return auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: id, Role: role}, Via: auth.ViaSession})
	}
	owner, kim, gus := as("owner", auth.RoleOwner), as("kim", auth.RoleMember), as("gus", auth.RoleVisitor)
	say := func(ctx context.Context, conv, message string) (string, bool) {
		t.Helper()
		p.mu.Lock()
		p.turns = nil
		p.mu.Unlock()
		stream, err := p.RunChat(ctx, "", conv, message, false, "", "")
		if err != nil {
			t.Fatal(err)
		}
		var b strings.Builder
		for c := range stream {
			b.WriteString(c.Content)
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		return b.String(), len(p.turns) > 0
	}
	first := "Make a private list called Zanzibar: tent, stove"
	c, err := p.Conversations.Create(owner, first, "", "")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := p.Private.Create(owner, contracts.PrivateItemInput{Kind: contracts.PrivateTable, Title: "Truck service", Rows: [][]string{{"Date"}, {"Mar 4"}}}); err != nil {
		t.Fatal(err)
	}
	for _, step := range []struct{ message, want string }{
		{first, "Made your private checklist."},
		{"Add quokka plush to my private Zanzibar list", "Added to your private list."},
		{"Check off tent on my private Zanzibar list", "Checked off on your private list."},
		{"Check off unicycle on my private Zanzibar list", "I couldn't tell which entry you mean. Say it as it's written on the list."},
		{"Private note: the xylophone code is 4417", "Kept in your private notes."},
		{"What's on my private Zanzibar list?", "Here it is."},
		{"What's on my private birthday list?", "I couldn't find a private note or list by that name. Say “Show my private notes” to see them."},
		{"Delete my private Zanzibar list", "To delete it for good, choose Delete."},
		{"Prviate note: the wombat is asleep", "Kept in your private notes."},
		{"What's in my private truck service table?", "Here it is."},
		{"Add new tires to my private truck service table", "That's a table, and I can't tell where it goes. Choose Edit to change it."},
		{"Show my private notes", "Here are your private notes. The Private notes page has them all."},
	} {
		if got, asked := say(owner, c.ID, step.message); got != step.want || asked {
			t.Errorf("%q: %q (asked a model: %v), want %q", step.message, got, asked, step.want)
		}
	}
	items, err := p.Private.List(owner, "zanzibar")
	if err != nil || len(items) != 1 {
		t.Fatalf("items = %+v, %v", items, err)
	}
	if e := items[0].Entries; len(e) != 3 || !e[0].Done || e[1].Done || e[2].Text != "Quokka plush" {
		t.Errorf("entries = %+v", e)
	}

	// The chat keeps which notes they were, and none of the words.
	messages, err := p.Conversations.ListMessages(owner, c.ID)
	if err != nil || len(messages) != 24 {
		t.Fatalf("%d messages, %v", len(messages), err)
	}
	for _, m := range messages {
		if m.Meta == nil || m.Meta.Private == nil {
			t.Errorf("%s %q isn't marked private", m.Role, m.Content)
		}
	}
	if last := messages[15].Meta.Private; !last.Delete || len(last.IDs) != 1 || last.IDs[0] != items[0].ID {
		t.Errorf("the request to delete = %+v", last)
	}
	if now, _ := p.Conversations.Get(owner, c.ID); now.Title != "Private notes" {
		t.Errorf("title = %q", now.Title)
	}
	if _, err := p.DB.SQL.Exec(`PRAGMA wal_checkpoint(TRUNCATE)`); err != nil {
		t.Fatal(err)
	}
	var file string
	if err := p.DB.SQL.QueryRow(`SELECT file FROM pragma_database_list WHERE name = 'main'`).Scan(&file); err != nil {
		t.Fatal(err)
	}
	files, _ := filepath.Glob(file + "*")
	for _, f := range files {
		raw, err := os.ReadFile(f)
		if err != nil {
			t.Fatal(err)
		}
		// The first title is only ever the app's, replaced above.
		for _, word := range []string{"quokka", "xylophone", "unicycle", "birthday"} {
			if strings.Contains(strings.ToLower(string(raw)), word) {
				t.Errorf("%s holds %q", filepath.Base(f), word)
			}
		}
	}

	// Someone else has their own notes, and a Visitor none.
	if got, _ := say(kim, "", "Show my private notes"); !strings.HasPrefix(got, "You have no private notes yet.") {
		t.Errorf("Kim: %q", got)
	}
	if _, asked := say(gus, "", "Show my private notes"); !asked {
		t.Error("a Visitor's request wasn't an ordinary message")
	}
	// Nor has an automation or an app's key, whoever's it is.
	for via, ctx := range map[string]context.Context{
		"automation": auth.AsPerson(context.Background(), auth.Person{ID: "owner", Role: auth.RoleOwner}),
		"key":        auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "owner", Role: auth.RoleOwner}, Via: auth.ViaAPIKey, KeyID: "k"}),
	} {
		if _, asked := say(ctx, "", "Show my private notes"); !asked {
			t.Errorf("%s reached private notes", via)
		}
	}
	// A phone app from before it had a card for them says where they are.
	phone := runlog.WithOrigin(owner, runlog.Origin{Client: "phone"})
	if got, _ := say(phone, "", "Show my private notes"); !strings.HasPrefix(got, "That's in Private notes") {
		t.Errorf("older phone: %q", got)
	}
	if got, _ := say(turnopts.WithPrivateCards(phone), "", "Show my private notes"); !strings.HasPrefix(got, "Here are your private notes") {
		t.Errorf("phone: %q", got)
	}

	// Locked, nothing is done or kept.
	if _, err := p.Private.SetPassphrase(owner, "a long passphrase"); err != nil {
		t.Fatal(err)
	}
	if err := p.Private.Lock(owner); err != nil {
		t.Fatal(err)
	}
	if got, asked := say(owner, c.ID, "Add wombat to my private Zanzibar list"); !strings.HasPrefix(got, "Your private notes are locked") || asked {
		t.Errorf("locked: %q, asked a model: %v", got, asked)
	}
	messages, _ = p.Conversations.ListMessages(owner, c.ID)
	if m := messages[len(messages)-2]; strings.Contains(strings.ToLower(m.Content), "wombat") {
		t.Errorf("the chat kept %q", m.Content)
	}
}
