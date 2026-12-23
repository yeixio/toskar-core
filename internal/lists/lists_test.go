package lists

import (
	"context"
	"errors"
	"path/filepath"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

func testStore(t *testing.T) (*Store, func(id string, role auth.Role) context.Context) {
	t.Helper()
	db, err := store.Open(filepath.Join(t.TempDir(), "t.db"))
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = db.Close() })
	if _, err := db.SQL.Exec(`INSERT INTO people (id, name, role) VALUES ('ada', 'Ada', 'admin'), ('sam', 'Sam', 'member'), ('kim', 'Kim', 'member')`); err != nil {
		t.Fatal(err)
	}
	return NewStore(db.SQL), func(id string, role auth.Role) context.Context {
		return auth.AsPerson(context.Background(), auth.Person{ID: id, Role: role})
	}
}

// Everyone adds to and checks off the same shopping list.
func TestSharedShoppingList(t *testing.T) {
	s, as := testStore(t)
	sam, kim := as("sam", auth.RoleMember), as("kim", auth.RoleMember)
	l, err := s.ByKey(sam, ShoppingKey)
	if err != nil || !l.Shopping || l.CanDelete || len(l.Items) != 0 {
		t.Fatalf("new shopping list %+v, %v", l, err)
	}
	if _, added, err := s.Add(sam, l.ID, "2% milk"); err != nil || !added {
		t.Fatal(added, err)
	}
	if _, added, err := s.Add(kim, l.ID, "2% Milk"); err != nil || added {
		t.Fatalf("the same item was added twice: %v %v", added, err)
	}
	if it, _, err := s.Add(kim, l.ID, " [Eggs](http://x.example)\n<img> "); err != nil || it.Text != "Eggs(http://x.example) img" || it.AddedBy != "Kim" {
		t.Fatalf("item %+v, %v", it, err)
	}
	if it, ok, err := s.CheckOff(kim, l.ID, "milk"); err != nil || !ok || it.Text != "2% milk" || it.DoneBy != "Kim" || it.AddedBy != "Sam" {
		t.Fatalf("checked off %+v %v %v", it, ok, err)
	}
	if _, ok, _ := s.CheckOff(kim, l.ID, "milk"); ok {
		t.Fatal("milk was checked off twice")
	}
	l, err = s.Get(sam, l.ID)
	if err != nil || len(l.Items) != 2 || l.Items[0].Done || !l.Items[1].Done {
		t.Fatalf("list %+v, %v", l, err)
	}
	// Adding it again puts it back instead of listing it twice.
	if it, added, err := s.Add(kim, l.ID, "2% milk"); err != nil || !added || it.Done || it.AddedBy != "Kim" || it.DoneBy != "" {
		t.Fatalf("put back %+v %v %v", it, added, err)
	}
	if n, err := s.CheckOffAll(sam, l.ID); err != nil || n != 2 {
		t.Fatal(n, err)
	}
	if err := s.RemoveDone(sam, l.ID); err != nil {
		t.Fatal(err)
	}
	if l, _ = s.Get(sam, l.ID); len(l.Items) != 0 {
		t.Fatalf("left %+v", l.Items)
	}
}

// Words that fit two items check off neither.
func TestCheckOffIsSure(t *testing.T) {
	s, as := testStore(t)
	sam := as("sam", auth.RoleMember)
	l, _ := s.ByKey(sam, ShoppingKey)
	for _, item := range []string{"Oat milk", "Soy milk", "Buttermilk", "Egg"} {
		if _, _, err := s.Add(sam, l.ID, item); err != nil {
			t.Fatal(err)
		}
	}
	if it, ok, _ := s.CheckOff(sam, l.ID, "milk"); ok {
		t.Fatalf("checked off %q", it.Text)
	}
	if it, ok, _ := s.CheckOff(sam, l.ID, "eggs"); !ok || it.Text != "Egg" {
		t.Fatalf("eggs: %+v %v", it, ok)
	}
}

func TestMakeAndDeleteLists(t *testing.T) {
	s, as := testStore(t)
	sam, kim, ada := as("sam", auth.RoleMember), as("kim", auth.RoleMember), as("ada", auth.RoleAdmin)
	l, err := s.Create(sam, "packing list")
	if err != nil || l.Name != "Packing list" || !l.CanDelete {
		t.Fatalf("made %+v, %v", l, err)
	}
	if _, err := s.Create(kim, "Packing"); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	if _, err := s.Create(kim, "Grocery list"); !errors.Is(err, ErrExists) {
		t.Fatal(err)
	}
	if _, err := s.Create(kim, "  "); !errors.Is(err, ErrName) {
		t.Fatal(err)
	}
	if err := s.Delete(kim, l.ID); !errors.Is(err, ErrNotYours) {
		t.Fatal(err)
	}
	it, _, err := s.Add(kim, l.ID, "Tent")
	if err != nil {
		t.Fatal(err)
	}
	text := "Two tents"
	if it, err = s.Update(sam, l.ID, it.ID, contracts.SharedListItemPatch{Text: &text}); err != nil || it.Text != text || it.AddedBy != "Kim" {
		t.Fatalf("reworded %+v, %v", it, err)
	}
	shopping, _ := s.ByKey(sam, ShoppingKey)
	if err := s.Remove(sam, shopping.ID, it.ID); !errors.Is(err, ErrItemNotFound) {
		t.Fatalf("removed through another list: %v", err)
	}
	if err := s.Delete(ada, shopping.ID); !errors.Is(err, ErrBuiltin) {
		t.Fatal(err)
	}
	if err := s.Delete(ada, l.ID); err != nil {
		t.Fatal(err)
	}
	if all, err := s.All(sam); err != nil || len(all) != 1 {
		t.Fatalf("left %+v, %v", all, err)
	}
}
