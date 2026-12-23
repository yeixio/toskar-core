package app

import (
	"context"
	"encoding/json"
	"strings"

	"github.com/yeixio/toskar-core/internal/auth"
	"github.com/yeixio/toskar-core/internal/locale"
	"github.com/yeixio/toskar-core/internal/personal"
	"github.com/yeixio/toskar-core/pkg/contracts"
)

// personalKey is the setting that holds how the person likes answers.
const personalKey = "personalization"

// PersonalStyle returns how the person likes answers (spec §38).
func (a *App) PersonalStyle(ctx context.Context) (personal.Style, error) {
	raw := a.personalString(ctx, personalKey, "")
	if raw == "" {
		return personal.Style{}, nil
	}
	var s personal.Style
	if err := json.Unmarshal([]byte(raw), &s); err != nil {
		return personal.Style{}, nil
	}
	if s.Tone == personal.ToneUnhinged && !a.mayBeUnhinged(ctx) {
		s.Tone = ""
	}
	return s, nil
}

// mayBeUnhinged says the unhinged tone is this person's own choice (#1368),
// not the Owner's they start from, and that an Admin allows it.
func (a *App) mayBeUnhinged(ctx context.Context) bool {
	if own := personalSettingKey(ctx, personalKey); own != personalKey {
		if _, ok, err := a.Settings.Get(ctx, own); err != nil || !ok {
			return false
		}
	}
	return a.personCapabilities(ctx).Allows(auth.CapCrudeTone)
}

// SetPersonalStyle checks and saves a style. It is kept apart from tool
// permissions, which it cannot change.
func (a *App) SetPersonalStyle(ctx context.Context, s personal.Style) (personal.Style, error) {
	s, err := s.Clean()
	if err != nil {
		return personal.Style{}, err
	}
	if s.Tone == personal.ToneUnhinged {
		if err := a.mayTurnUnhinged(ctx); err != nil {
			return personal.Style{}, err
		}
	}
	raw, err := json.Marshal(s)
	if err != nil {
		return personal.Style{}, err
	}
	return s, a.setPersonal(ctx, personalKey, string(raw))
}

// mayTurnUnhinged refuses the unhinged tone to someone an Admin didn't allow
// it, and from a phone, tablet, or other app with a key: those say nothing
// about it, as their stores' age ratings expect, and only keep it once it's
// on.
func (a *App) mayTurnUnhinged(ctx context.Context) error {
	if !a.personCapabilities(ctx).Allows(auth.CapCrudeTone) {
		return a.capabilityOff(ctx, auth.CapCrudeTone)
	}
	if auth.PrincipalFrom(ctx).Via != auth.ViaAPIKey {
		return nil
	}
	if now, err := a.PersonalStyle(ctx); err == nil && now.Tone == personal.ToneUnhinged {
		return nil
	}
	return contracts.Errorf("TONE_BROWSER_ONLY", nil, "turn this tone on in Settings › Personalization, in a web browser")
}

// Each person keeps their own App language, assistant language, and
// personalization (#206). The Owner's are the install's, which everyone
// else starts from until they choose their own, and which notifications
// and the desktop use.
var personalKeys = map[string]bool{
	"ui_locale":               true,
	"assistant_language_mode": true,
	"assistant_language":      true,
	personalKey:               true,
	// Whether answers may offer a better-fitting model (#707).
	"suggest_models": true,
	// Whether voice chat plays the thinking sound (#1334).
	"thinking_sound": true,
	// Whether a person's finished automations post to the desktop (#1391).
	"notify_task_finish": true,
	// The voice persona a person reads aloud in (#1319).
	settingVoicePersona: true,
	// The character a person sees in voice chat (#1369).
	settingVoiceAvatar: true,
	// The phrases a person hears while an answer waits on a tool (#1493).
	settingVoiceFillers: true,
}

// personalSettingKey is where ctx's person keeps key.
func personalSettingKey(ctx context.Context, key string) string {
	if id := auth.PersonID(ctx); personalKeys[key] && id != "" && id != auth.OwnerID {
		return key + "@" + id
	}
	return key
}

// personalString is ctx's person's value for key, or the Owner's while
// they haven't chosen one, or def. A choice of "" (such as the system
// language) is a choice too.
func (a *App) personalString(ctx context.Context, key, def string) string {
	if a.Settings == nil {
		return def
	}
	if own := personalSettingKey(ctx, key); own != key {
		if v, ok, err := a.Settings.Get(ctx, own); err == nil && ok {
			if v == "" {
				return def
			}
			return v
		}
	}
	v, _ := a.Settings.GetString(ctx, key, def)
	return v
}

// setPersonal saves ctx's person's value for key.
func (a *App) setPersonal(ctx context.Context, key, value string) error {
	return a.Settings.Set(ctx, personalSettingKey(ctx, key), value)
}

// personalBlock is the style as instructions for a turn, or "". Where others
// read or hear the answers, in a shared project or an automation's
// notification, the unhinged tone stays out (#1368).
func (a *App) personalBlock(ctx context.Context, shared bool) string {
	s, err := a.PersonalStyle(ctx)
	if err != nil {
		return ""
	}
	if s.Tone == personal.ToneUnhinged && (shared || strings.HasPrefix(auth.PrincipalFrom(ctx).Via, auth.ViaSystem)) {
		s.Tone = ""
	}
	return s.Block()
}

// locationBlock is where the person said they are, for a question that
// needs it, or "" (#210).
func (a *App) locationBlock(ctx context.Context, message string) string {
	s, err := a.PersonalStyle(ctx)
	if err != nil {
		return ""
	}
	if pos, ok := locale.PositionFrom(ctx); ok {
		return s.LocationBlock(message, &pos)
	}
	return s.LocationBlock(message, nil)
}

// personalLocation is where the person asking is, or "": the places tools
// start there when no place is named (#210). Their device's position, when
// it sent one, comes before the place they typed (#1310).
func (a *App) personalLocation(ctx context.Context) string {
	if pos, ok := locale.PositionFrom(ctx); ok {
		return pos.String()
	}
	s, err := a.PersonalStyle(ctx)
	if err != nil {
		return ""
	}
	return s.Location
}
