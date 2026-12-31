package auth

import "strings"

// What each role may reach on the control API (#206, #203), by method and
// route template, such as "GET /api/v1/conversations/{id}/messages".
// Visitors chat; Members use Toskar for themselves: their own chats,
// memories, files, and automations, with the shared models, profiles,
// knowledge, and tools to read. Everything else, such as models, tools,
// knowledge sources, computers, keys, people, and settings, is for Admins,
// and erasing everything is the Owner's alone. A route not listed here
// needs an Admin, so a new one is closed until it is given a role.

// visitorRoutes are what everyone signed in may reach.
var visitorRoutes = map[string]bool{
	"GET /api/v1/remote-access/route": true,
	"GET /api/v1/health":              true,
	"GET /api/v1/version":             true,
	"GET /api/v1/license":             true,
	"GET /api/v1/me":                  true,
	// Changing one's own password, such as one an Admin set (#592).
	"POST /api/v1/me/password":     true,
	"PATCH /api/v1/me/preferences": true,
	// One's own thinking sound (#1484).
	"GET /api/v1/me/thinking-sound":    true,
	"PUT /api/v1/me/thinking-sound":    true,
	"DELETE /api/v1/me/thinking-sound": true,
	// One's own voice chat avatar (#1477).
	"GET /api/v1/me/avatar":                                 true,
	"GET /api/v1/me/avatar/car":                             true,
	"PUT /api/v1/me/avatar":                                 true,
	"DELETE /api/v1/me/avatar":                              true,
	"GET /api/v1/me/devices":                                true,
	"GET /api/v1/me/push":                                   true,
	"PUT /api/v1/me/push":                                   true,
	"DELETE /api/v1/me/push":                                true,
	"DELETE /api/v1/me/devices/{id}":                        true,
	"DELETE /api/v1/me/device":                              true,
	"POST /api/v1/me/devices":                               true,
	"POST /api/v1/devices/pairing":                          true,
	"GET /api/v1/devices/pairing":                           true,
	"DELETE /api/v1/devices/pairing":                        true,
	"GET /api/v1/personalization":                           true,
	"PUT /api/v1/personalization":                           true,
	"POST /api/v1/session":                                  true,
	"DELETE /api/v1/session":                                true,
	"GET /api/v1/invites/{token}":                           true,
	"POST /api/v1/invites/{token}":                          true,
	"GET /api/v1/oidc":                                      true,
	"GET /api/v1/portals/{slug}/page":                       true,
	"POST /api/v1/portals/{slug}/enter":                     true,
	"GET /api/v1/oidc/start":                                true,
	"GET /api/v1/oidc/callback":                             true,
	"GET /api/v1/settings":                                  true,
	"GET /api/v1/tls":                                       true,
	"GET /api/v1/events":                                    true,
	"GET /api/v1/profiles":                                  true,
	"GET /api/v1/profiles/{id}":                             true,
	"GET /api/v1/models":                                    true,
	"GET /api/v1/models/running":                            true,
	"GET /api/v1/nodes":                                     true,
	"POST /api/v1/chat":                                     true,
	"POST /api/v1/models/warm":                              true,
	"POST /api/v1/chat/stop":                                true,
	"POST /api/v1/chat/tool-results":                        true,
	"POST /api/v1/tools/decide":                             true,
	"GET /api/v1/conversations":                             true,
	"POST /api/v1/conversations":                            true,
	"PATCH /api/v1/conversations/{id}":                      true,
	"DELETE /api/v1/conversations/{id}":                     true,
	"POST /api/v1/conversations/delete":                     true,
	"GET /api/v1/conversations/{id}/messages":               true,
	"GET /api/v1/conversations/{id}/turn":                   true,
	"GET /api/v1/conversations/{id}/pages/{page}":           true,
	"POST /api/v1/conversations/{id}/pages/{page}/call":     true,
	"POST /api/v1/conversations/{id}/pages/{page}/resource": true,
	"GET /api/v1/conversations/{id}/share":                  true,
	"POST /api/v1/conversations/{id}/share":                 true,
	"DELETE /api/v1/conversations/{id}/share":               true,
	"GET /api/v1/shared":                                    true,
	// Each person brings their own history from another assistant (#1578).
	"GET /api/v1/imports/chats":              true,
	"POST /api/v1/imports/chats":             true,
	"DELETE /api/v1/imports/chats":           true,
	"GET /api/v1/imports/chats/suggestions":  true,
	"POST /api/v1/imports/chats/suggestions": true,
	// One's own projects, as one's own chats (#1136); a project's folder
	// needs an Admin, which the handler checks.
	"GET /api/v1/projects":                      true,
	"POST /api/v1/projects":                     true,
	"GET /api/v1/projects/{id}":                 true,
	"PATCH /api/v1/projects/{id}":               true,
	"DELETE /api/v1/projects/{id}":              true,
	"POST /api/v1/projects/{id}/files":          true,
	"DELETE /api/v1/projects/{id}/files/{name}": true,
	"GET /api/v1/projects/{id}/members":         true,
	"PUT /api/v1/projects/{id}/members":         true,
	"DELETE /api/v1/projects/{id}/members/me":   true,
	"GET /api/v1/projects/{id}/chats":           true,
	"GET /api/v1/projects/{id}/chats/{chat}":    true,
	// Auto-compact, for one's own chats (#342).
	"GET /api/v1/conversations/{id}/summary":              true,
	"PUT /api/v1/conversations/{id}/summary":              true,
	"POST /api/v1/conversations/{id}/compact":             true,
	"POST /api/v1/conversations/{id}/from-summary":        true,
	"PUT /api/v1/conversations/{id}/messages/{mid}/shown": true,
	"GET /api/v1/conversations/{id}/artifacts":            true,
	"POST /api/v1/artifacts":                              true,
	"GET /api/v1/artifacts/{id}":                          true,
	"GET /api/v1/artifacts/{id}/content":                  true,
	"DELETE /api/v1/artifacts/{id}":                       true,
	"POST /api/v1/speech":                                 true,
	"POST /api/v1/speech/transcribe":                      true,
	"POST /api/v1/speech/say":                             true,
	"GET /api/v1/voice/realtime":                          true,
	"POST /api/v1/voice/turn":                             true,
	"GET /api/v1/tools":                                   true,
	"GET /api/v1/training/deployed":                       true,
}

// memberRoutes are, besides the visitors', what Members may reach.
var memberRoutes = map[string]bool{
	// Only a computer that Toskar wakes by itself (#1362).
	"POST /api/v1/nodes/{id}/wake": true,
	// Voice personas: everyone picks their own; Admins make them (#1319).
	"GET /api/v1/voice/personas": true,
	"PUT /api/v1/voice/persona":  true,
	// The AI news from toskar.ai (#750); installing a model it names is an
	// Admin's.
	"GET /api/v1/news": true,

	// Anyone signed in may report a problem; only an Admin's report has
	// Core's log (#588).
	"GET /api/v1/diagnostics/report":  true,
	"POST /api/v1/diagnostics/report": true,

	// One's own encrypted notes and checklists (#453).
	"GET /api/v1/private":               true,
	"DELETE /api/v1/private":            true,
	"PUT /api/v1/private/passphrase":    true,
	"DELETE /api/v1/private/passphrase": true,
	"POST /api/v1/private/unlock":       true,
	"POST /api/v1/private/lock":         true,
	"GET /api/v1/private/items":         true,
	"POST /api/v1/private/items":        true,
	"POST /api/v1/private/items/delete": true,
	"GET /api/v1/private/items/{id}":    true,
	"PUT /api/v1/private/items/{id}":    true,
	"DELETE /api/v1/private/items/{id}": true,

	// One's own notes and recordings.
	"GET /api/v1/notes":                   true,
	"POST /api/v1/notes":                  true,
	"GET /api/v1/notes/{id}":              true,
	"PATCH /api/v1/notes/{id}":            true,
	"DELETE /api/v1/notes/{id}":           true,
	"POST /api/v1/notes/{id}/recording":   true,
	"DELETE /api/v1/notes/{id}/recording": true,
	"POST /api/v1/notes/{id}/summarize":   true,
	"POST /api/v1/notes/{id}/chat":        true,

	// The lists every Member shares, such as the shopping list (#1364).
	"GET /api/v1/lists":                      true,
	"POST /api/v1/lists":                     true,
	"DELETE /api/v1/lists/{id}":              true,
	"POST /api/v1/lists/{id}/items":          true,
	"PATCH /api/v1/lists/{id}/items/{item}":  true,
	"DELETE /api/v1/lists/{id}/items/{item}": true,
	"DELETE /api/v1/lists/{id}/done":         true,

	"GET /api/v1/memory":         true,
	"POST /api/v1/memory":        true,
	"PATCH /api/v1/memory/{id}":  true,
	"DELETE /api/v1/memory/{id}": true,
	// Each person's own learning: the switch, undo, and suggestions for
	// the memories they saved (#1589).
	"GET /api/v1/memory/learning":              true,
	"PUT /api/v1/memory/learning":              true,
	"GET /api/v1/memory/services":              true,
	"DELETE /api/v1/memory/services":           true,
	"DELETE /api/v1/memory/services/{service}": true,
	"POST /api/v1/memory/restore":              true,
	"POST /api/v1/memory/changes/{id}/undo":    true,
	"POST /api/v1/memory/changes/{id}/accept":  true,
	"POST /api/v1/memory/changes/{id}/dismiss": true,

	"GET /api/v1/automations":                                      true,
	"POST /api/v1/automations":                                     true,
	"POST /api/v1/automations/preview":                             true,
	"POST /api/v1/conversations/{id}/automation-drafts/{draft_id}": true,
	"POST /api/v1/automations/parse":                               true,
	"GET /api/v1/automations/{id}":                                 true,
	"PATCH /api/v1/automations/{id}":                               true,
	"DELETE /api/v1/automations/{id}":                              true,
	"POST /api/v1/automations/{id}/run":                            true,
	"POST /api/v1/automations/{id}/pause":                          true,
	"POST /api/v1/automations/{id}/resume":                         true,
	"GET /api/v1/automations/{id}/runs":                            true,
	"DELETE /api/v1/automations/{id}/runs":                         true,
	"DELETE /api/v1/automations/{id}/runs/{run_id}":                true,
	"POST /api/v1/automations/{id}/runs/{run_id}/chat":             true,
	"POST /api/v1/automations/{id}/hook":                           true,

	"GET /api/v1/notifications":               true,
	"GET /api/v1/notifications/{id}":          true,
	"POST /api/v1/notifications/read":         true,
	"POST /api/v1/notifications/{id}/dismiss": true,

	"GET /api/v1/knowledge/sources":                        true,
	"GET /api/v1/knowledge/sources/{id}":                   true,
	"GET /api/v1/knowledge/sources/{id}/content":           true,
	"GET /api/v1/knowledge/sources/{id}/meanings":          true,
	"GET /api/v1/knowledge/sources/{id}/meanings/versions": true,
	"POST /api/v1/knowledge/search":                        true,

	// Swarms (#1135): Members and up start them, and use their own.
	"GET /api/v1/swarms":            true,
	"POST /api/v1/swarms":           true,
	"GET /api/v1/swarms/{id}":       true,
	"DELETE /api/v1/swarms/{id}":    true,
	"POST /api/v1/swarms/{id}/stop": true,

	"GET /api/v1/tools/{id}":      true,
	"GET /api/v1/tools/providers": true,
	"GET /api/v1/capabilities":    true,
	"GET /api/v1/hardware":        true,
}

// ownerRoutes are the Owner's alone.
var ownerRoutes = map[string]bool{
	"POST /api/v1/settings/reset": true,
	// Only the desktop app on this computer, with its secret (#336).
	"PUT /api/v1/license": true,
}

// RoleNeeded is the least role that may make a request, by its method and
// route template.
func RoleNeeded(method, route string) Role {
	key := strings.ToUpper(method) + " " + route
	switch {
	case visitorRoutes[key]:
		return RoleVisitor
	case memberRoutes[key]:
		return RoleMember
	case ownerRoutes[key]:
		return RoleOwner
	}
	return RoleAdmin
}

// RoleRoutes lists the routes given a role below Admin or the Owner's, for
// a test that each is served.
func RoleRoutes() []string {
	var out []string
	for _, m := range []map[string]bool{visitorRoutes, memberRoutes, ownerRoutes} {
		for k := range m {
			out = append(out, k)
		}
	}
	return out
}
