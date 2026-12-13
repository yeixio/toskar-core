package app

import (
	"context"
	"path/filepath"
	"strings"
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

// Chats waiting for an idle pass are run once each, oldest first, and a
// turn that's answering keeps the computer busy (#1589).
func TestLearnQueueAndBusy(t *testing.T) {
	var q learnQueue
	q.jobs = map[string]learnJob{}
	for _, id := range []string{"c1", "c2", "c1"} {
		if _, waiting := q.jobs[id]; !waiting {
			q.order = append(q.order, id)
		}
		q.jobs[id] = learnJob{modelID: "m-" + id}
	}
	var got []string
	for {
		id, job, ok := q.next()
		if !ok {
			break
		}
		got = append(got, id+"/"+job.modelID)
	}
	if strings.Join(got, ",") != "c1/m-c1,c2/m-c2" || q.running {
		t.Errorf("ran %v, running %v", got, q.running)
	}

	a := &App{workTokens: map[string]int{}}
	if a.busy() {
		t.Error("nothing is answering")
	}
	a.workTokens["local"] = 120
	if !a.busy() {
		t.Error("a turn is answering")
	}
}
