package app

import (
	"context"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
)

// "Add milk to the shopping list" is done without a model, for everyone
// (#1364).
func TestSharedListInChat(t *testing.T) {
	p := newProjectTurns(t)
	if _, err := p.DB.SQL.Exec(`INSERT INTO people (id, name, role) VALUES ('kim', 'Kim', 'member'), ('gus', 'Gus', 'visitor')`); err != nil {
		t.Fatal(err)
	}
	as := func(id string, role auth.Role) context.Context {
		return auth.AsPerson(context.Background(), auth.Person{ID: id, Role: role})
	}
	owner, kim, gus := as("owner", auth.RoleOwner), as("kim", auth.RoleMember), as("gus", auth.RoleVisitor)
	// say returns the answer, and whether a model gave it.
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
	chat := func(ctx context.Context) string {
		t.Helper()
		c, err := p.Conversations.Create(ctx, "Groceries", "", "")
		if err != nil {
			t.Fatal(err)
		}
		return c.ID
	}
	mine, theirs := chat(owner), chat(kim)
	for _, step := range []struct {
		ctx           context.Context
		conv          string
		message, want string
	}{
		{owner, mine, "Add milk and eggs to the shopping list", "Added to the shared list “Shopping”: Milk, Eggs."},
		{kim, theirs, "Add eggs, bread to the grocery list", "Added to the shared list “Shopping”: Bread. Already on “Shopping”: Eggs."},
		{kim, theirs, "Was steht auf der Einkaufsliste?", "Auf der gemeinsamen Liste „Einkaufen“:\n\n- Milk\n- Eggs\n- Bread"},
		{owner, mine, "take milk off the shopping list", "Checked off on “Shopping”: Milk."},
		{owner, mine, "take milk off the shopping list", "I couldn't tell which item on “Shopping” is: Milk. Say it as it's written on the list."},
		{owner, mine, "Create a shared list called Packing", "Made the shared list “Packing”. Every Member and Admin on this Toskar can see it and add to it."},
		{kim, theirs, "Create a shared list called packing", "There's already a list with that name."},
		{kim, theirs, "Add a tent to the packing list", "Added to the shared list “Packing”: A tent."},
		{kim, theirs, "clear the shopping list", "Checked off everything on “Shopping”. The Shared lists page can put things back."},
		{owner, mine, "what's on the shopping list?", "Nothing is on the shared list “Shopping” right now."},
	} {
		if got, model := say(step.ctx, step.conv, step.message); got != step.want || model {
			t.Errorf("%q answered %q (model %v), want %q", step.message, got, model, step.want)
		}
	}
	// A Visitor's message is an ordinary one.
	if got, model := say(gus, chat(gus), "What's on the shopping list?"); !model {
		t.Errorf("a Visitor was told %q", got)
	}
	// Where the model wrote a shopping list, "the shopping list" is that one.
	drafted := chat(owner)
	_, _ = p.Conversations.AddMessage(owner, drafted, "user", "Write a shopping list for lasagna")
	_, _ = p.Conversations.AddMessage(owner, drafted, "assistant", "- Pasta sheets\n- Ricotta")
	if got, model := say(owner, drafted, "Add eggs to the shopping list"); !model {
		t.Errorf("the drafted list was passed over: %q", got)
	}
	// A recipe isn't a shopping list.
	recipe := chat(owner)
	_, _ = p.Conversations.AddMessage(owner, recipe, "user", "How do I make lasagna?")
	_, _ = p.Conversations.AddMessage(owner, recipe, "assistant", "- Pasta sheets\n- Ricotta")
	if got, model := say(owner, recipe, "Add ricotta to the shopping list"); model || got != "Added to the shared list “Shopping”: Ricotta." {
		t.Errorf("after a recipe: %q, model %v", got, model)
	}
}
