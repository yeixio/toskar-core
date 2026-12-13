package app

import (
	"context"
	"path/filepath"
	"testing"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/store"
	"github.com/yeixio/toskar-core/internal/store/repositories"
)

// Learning follows the Admin's default until a person chooses (#1589).
func TestLearningFollowsTheAdminsDefault(t *testing.T) {
	db, err := store.Open(filepath.Join(t.TempDir(), "test.db"))
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	a := &App{Settings: repositories.NewSettingsRepo(db.SQL)}
	sam := auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "sam", Role: auth.RoleMember}})
	kim := auth.WithPrincipal(context.Background(), auth.Principal{Person: auth.Person{ID: "kim", Role: auth.RoleMember}})
	if !a.LearningOn(sam) {
		t.Fatal("learning should start on")
	}
	if err := a.SetLearning(kim, true); err != nil {
		t.Fatal(err)
	}
	if err := a.Settings.SetBool(context.Background(), settingMemoryLearnDefault, false); err != nil {
		t.Fatal(err)
	}
	if a.LearningOn(sam) {
		t.Error("sam hasn't chosen, so the default off applies")
	}
	if !a.LearningOn(kim) {
		t.Error("kim turned it on, whatever the default")
	}
}
