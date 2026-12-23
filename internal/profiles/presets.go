package profiles

import (
	"strings"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// PresetIDs for built-in profile templates.
const (
	PresetGeneral     = "general-assistant"
	PresetProgramming = "programming"
	PresetResearch    = "research"
	PresetCustom      = "custom"
)

// IsPreset reports whether id is a built-in profile template.
func IsPreset(id string) bool {
	switch id {
	case PresetGeneral, PresetProgramming, PresetResearch, PresetCustom:
		return true
	default:
		return false
	}
}

// BuiltInPresets returns default profile templates.
func BuiltInPresets() []Profile {
	return []Profile{
		{
			ID:             PresetGeneral,
			Name:           "General Assistant",
			Purpose:        "general",
			OrchestratorID: "simple",
			NodePolicy:     contracts.NodePolicy{Mode: "automatic"},
			Roles: []contracts.ModelRole{
				{Role: "assistant", Required: false},
			},
			Tools: defaultToolPolicies(),
		},
		{
			ID:             PresetProgramming,
			Name:           "Programming",
			Purpose:        "coding",
			OrchestratorID: "simple",
			NodePolicy:     contracts.NodePolicy{Mode: "automatic"},
			// One model answers, as in the other profiles: on 4B and 9B
			// models Team passed no more of the quality set and took two to
			// three times as long (#1208). Team stays a choice.
			Roles: []contracts.ModelRole{
				{Role: RolePrimary, Required: false},
			},
			Tools: codingToolPolicies(),
		},
		{
			ID:             PresetResearch,
			Name:           "Research",
			Purpose:        "research",
			OrchestratorID: "simple",
			NodePolicy:     contracts.NodePolicy{Mode: "automatic"},
			Roles: []contracts.ModelRole{
				{Role: RolePrimary, Required: false},
			},
			Tools: researchToolPolicies(),
		},
		{
			ID:             PresetCustom,
			Name:           "Custom",
			Purpose:        "custom",
			OrchestratorID: "simple",
			NodePolicy:     contracts.NodePolicy{Mode: "manual"},
			Roles: []contracts.ModelRole{
				{Role: "assistant", Required: false},
			},
			Tools: offlineToolPolicies(),
		},
	}
}

func defaultToolPolicies() []contracts.ToolPolicy {
	return generalToolPolicies()
}

func generalToolPolicies() []contracts.ToolPolicy {
	return []contracts.ToolPolicy{
		{ToolID: "internet.search", Policy: "allow"},
		{ToolID: "browser.open", Policy: "allow"},
		{ToolID: "browser.extract", Policy: "allow"},
		{ToolID: "browser.screenshot", Policy: "allow"},
		{ToolID: "browser.handover", Policy: "allow"},
		{ToolID: "browser.close", Policy: "allow"},
		{ToolID: "browser.click", Policy: "ask"},
		{ToolID: "browser.type", Policy: "ask"},
		{ToolID: "browser.download", Policy: "ask"},
		{ToolID: "places.search", Policy: "allow"},
		{ToolID: "places.details", Policy: "allow"},
		{ToolID: "maps.route", Policy: "allow"},
		{ToolID: "maps.distance", Policy: "allow"},
		{ToolID: "internet.open", Policy: "allow"},
		{ToolID: "filesystem.search", Policy: "allow"},
		{ToolID: "filesystem.read", Policy: "allow"},
		{ToolID: "filesystem.write", Policy: "ask"},
		{ToolID: "files.create", Policy: "allow"},
		{ToolID: "spreadsheet.analyze", Policy: "allow"},
		{ToolID: "code.execute", Policy: "ask"},
		{ToolID: "speech.transcribe", Policy: "allow"},
		{ToolID: "speech.synthesize", Policy: "allow"},
		{ToolID: "image.generate", Policy: "allow"},
		{ToolID: "video.generate", Policy: "allow"},
		{ToolID: "video.extend", Policy: "allow"},
		{ToolID: "video.shots", Policy: "ask"},
		{ToolID: "video.edit", Policy: "allow"},
		{ToolID: "image.edit", Policy: "allow"},
		{ToolID: "comfyui.run", Policy: "allow"},
		{ToolID: "automations.schedule", Policy: "allow"},
		{ToolID: "automations.results", Policy: "allow"},
		{ToolID: "data.schema", Policy: "allow"},
		{ToolID: "data.query", Policy: "allow"},
		{ToolID: "data.remember", Policy: "allow"},
		{ToolID: "news.read", Policy: "allow"},
		{ToolID: "terminal", Policy: "ask"},
		{ToolID: "git.status", Policy: "allow"},
		{ToolID: "git.diff", Policy: "allow"},
		{ToolID: "git.log", Policy: "allow"},
		{ToolID: "git.show", Policy: "allow"},
		{ToolID: "git.add", Policy: "ask"},
		{ToolID: "git.commit", Policy: "ask"},
		{ToolID: "git.push", Policy: "ask-each-time"},
	}
}

func codingToolPolicies() []contracts.ToolPolicy {
	return []contracts.ToolPolicy{
		{ToolID: "internet.search", Policy: "allow"},
		{ToolID: "browser.open", Policy: "allow"},
		{ToolID: "browser.extract", Policy: "allow"},
		{ToolID: "browser.screenshot", Policy: "allow"},
		{ToolID: "browser.handover", Policy: "allow"},
		{ToolID: "browser.close", Policy: "allow"},
		{ToolID: "browser.click", Policy: "ask"},
		{ToolID: "browser.type", Policy: "ask"},
		{ToolID: "browser.download", Policy: "ask"},
		{ToolID: "places.search", Policy: "allow"},
		{ToolID: "places.details", Policy: "allow"},
		{ToolID: "maps.route", Policy: "allow"},
		{ToolID: "maps.distance", Policy: "allow"},
		{ToolID: "internet.open", Policy: "allow"},
		{ToolID: "filesystem.search", Policy: "allow"},
		{ToolID: "filesystem.read", Policy: "allow"},
		{ToolID: "filesystem.write", Policy: "ask"},
		{ToolID: "files.create", Policy: "allow"},
		{ToolID: "spreadsheet.analyze", Policy: "allow"},
		{ToolID: "code.execute", Policy: "ask"},
		{ToolID: "speech.transcribe", Policy: "allow"},
		{ToolID: "speech.synthesize", Policy: "allow"},
		{ToolID: "image.generate", Policy: "allow"},
		{ToolID: "video.generate", Policy: "allow"},
		{ToolID: "video.extend", Policy: "allow"},
		{ToolID: "video.shots", Policy: "ask"},
		{ToolID: "video.edit", Policy: "allow"},
		{ToolID: "image.edit", Policy: "allow"},
		{ToolID: "comfyui.run", Policy: "allow"},
		{ToolID: "automations.schedule", Policy: "allow"},
		{ToolID: "automations.results", Policy: "allow"},
		{ToolID: "data.schema", Policy: "allow"},
		{ToolID: "data.query", Policy: "allow"},
		{ToolID: "data.remember", Policy: "allow"},
		{ToolID: "news.read", Policy: "allow"},
		{ToolID: "terminal", Policy: "ask"},
		{ToolID: "git.status", Policy: "allow"},
		{ToolID: "git.diff", Policy: "allow"},
		{ToolID: "git.log", Policy: "allow"},
		{ToolID: "git.show", Policy: "allow"},
		{ToolID: "git.add", Policy: "ask"},
		{ToolID: "git.commit", Policy: "ask"},
		{ToolID: "git.push", Policy: "ask-each-time"},
	}
}

func researchToolPolicies() []contracts.ToolPolicy {
	return []contracts.ToolPolicy{
		{ToolID: "internet.search", Policy: "allow"},
		{ToolID: "browser.open", Policy: "allow"},
		{ToolID: "browser.extract", Policy: "allow"},
		{ToolID: "browser.screenshot", Policy: "allow"},
		{ToolID: "browser.handover", Policy: "allow"},
		{ToolID: "browser.close", Policy: "allow"},
		{ToolID: "browser.click", Policy: "ask"},
		{ToolID: "browser.type", Policy: "ask"},
		{ToolID: "browser.download", Policy: "ask"},
		{ToolID: "places.search", Policy: "allow"},
		{ToolID: "places.details", Policy: "allow"},
		{ToolID: "maps.route", Policy: "allow"},
		{ToolID: "maps.distance", Policy: "allow"},
		{ToolID: "internet.open", Policy: "allow"},
		{ToolID: "filesystem.search", Policy: "allow"},
		{ToolID: "filesystem.read", Policy: "allow"},
		{ToolID: "filesystem.write", Policy: "ask"},
		{ToolID: "files.create", Policy: "allow"},
		{ToolID: "spreadsheet.analyze", Policy: "allow"},
		{ToolID: "code.execute", Policy: "ask"},
		{ToolID: "speech.transcribe", Policy: "allow"},
		{ToolID: "speech.synthesize", Policy: "allow"},
		{ToolID: "image.generate", Policy: "allow"},
		{ToolID: "video.generate", Policy: "allow"},
		{ToolID: "video.extend", Policy: "allow"},
		{ToolID: "video.shots", Policy: "ask"},
		{ToolID: "video.edit", Policy: "allow"},
		{ToolID: "image.edit", Policy: "allow"},
		{ToolID: "comfyui.run", Policy: "allow"},
		{ToolID: "automations.schedule", Policy: "allow"},
		{ToolID: "automations.results", Policy: "allow"},
		{ToolID: "data.schema", Policy: "allow"},
		{ToolID: "data.query", Policy: "allow"},
		{ToolID: "data.remember", Policy: "allow"},
		{ToolID: "news.read", Policy: "allow"},
		{ToolID: "terminal", Policy: "deny"},
		{ToolID: "git.status", Policy: "allow"},
		{ToolID: "git.diff", Policy: "deny"},
		{ToolID: "git.add", Policy: "deny"},
		{ToolID: "git.commit", Policy: "deny"},
		{ToolID: "git.push", Policy: "deny"},
	}
}

func offlineToolPolicies() []contracts.ToolPolicy {
	policies := generalToolPolicies()
	for i := range policies {
		// Writing a file asks first, as in the other presets (#1206).
		if policies[i].ToolID == "filesystem.write" {
			continue
		}
		// Files stay on this computer, so they work offline.
		if strings.HasPrefix(policies[i].ToolID, "filesystem.") || policies[i].ToolID == "files.create" || policies[i].ToolID == "spreadsheet.analyze" || policies[i].ToolID == "automations.schedule" || policies[i].ToolID == "automations.results" || strings.HasPrefix(policies[i].ToolID, "data.") ||
			strings.HasPrefix(policies[i].ToolID, "speech.") || strings.HasPrefix(policies[i].ToolID, "image.") || strings.HasPrefix(policies[i].ToolID, "video.") {
			policies[i].Policy = "allow"
			continue
		}
		policies[i].Policy = "deny"
	}
	return policies
}
