package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/gorilla/mux"
	"github.com/yeixio/toskar-core/internal/automations"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// A phone makes the automation an answer drafted, and only as drafted.
func TestCreateDraftedAutomation(t *testing.T) {
	var made []automations.CreateInput
	srv := NewServer(Dependencies{
		ListMessages: func(_ context.Context, id string) ([]contracts.Message, error) {
			if id != "mine" {
				return nil, nil
			}
			return []contracts.Message{
				{Role: "user", Content: "Tell me every morning if it will rain"},
				{Role: "assistant", Meta: &contracts.MessageMeta{Automation: &contracts.AutomationDraft{
					ID: "d1", Name: "Rain", Prompt: "Will it rain today?",
					Schedule:     json.RawMessage(`{"kind":"daily","time_zone":"America/Juneau","hour":8,"minute":0}`),
					Notification: json.RawMessage(`{"mode":"always"}`),
				}}},
			}, nil
		},
		CreateAutomation: func(_ context.Context, in automations.CreateInput) (automations.Automation, error) {
			made = append(made, in)
			return automations.Automation{ID: "a1", Name: in.Name, DraftID: in.DraftID}, nil
		},
	})
	post := func(chat, draft string) *httptest.ResponseRecorder {
		rec := httptest.NewRecorder()
		r := httptest.NewRequest(http.MethodPost, "/api/v1/conversations/"+chat+"/automation-drafts/"+draft, nil)
		srv.handleCreateDraftedAutomation(rec, mux.SetURLVars(r, map[string]string{"id": chat, "draft_id": draft}))
		return rec
	}
	if rec := post("mine", "d1"); rec.Code != http.StatusCreated {
		t.Fatalf("mine: %d %s", rec.Code, rec.Body)
	}
	for _, where := range [][2]string{{"mine", "other"}, {"theirs", "d1"}} {
		if rec := post(where[0], where[1]); rec.Code != http.StatusNotFound {
			t.Errorf("%v: %d", where, rec.Code)
		}
	}
	if len(made) != 1 {
		t.Fatalf("made %d", len(made))
	}
	in := made[0]
	if in.Prompt != "Will it rain today?" || in.Schedule.Hour != 8 || in.ConversationID != "mine" || in.DraftID != "d1" || in.ProfileID != "general-assistant" {
		t.Errorf("made %+v", in)
	}
}
