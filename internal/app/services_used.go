package app

import (
	"context"
	"slices"
	"strings"

	"github.com/yeixio/toskar-core/internal/muninn"
	"github.com/yeixio/toskar-core/internal/profiles"
	"github.com/yeixio/toskar-core/internal/runlog"
	"github.com/yeixio/toskar-core/internal/tools"
)

// Which connected service a person uses for what (#192), learned with
// "Learn from conversations" and kept in muninn.

// connectedService is the service a tool comes from, or "" for a built-in
// one or an app's own for one chat.
func connectedService(def tools.Definition) string {
	if strings.HasPrefix(def.Source, tools.SourceClientPrefix) {
		return ""
	}
	service, _, _ := strings.Cut(def.ID, ".")
	return service
}

// servicesOffered are the connected services a profile may use now.
func (a *App) servicesOffered(profile profiles.Profile) []string {
	var out []string
	for _, def := range tools.ConnectedDefinitions() {
		service := connectedService(def)
		if service == "" || slices.Contains(out, service) || a.Tools.IsDisabled(def.ID) ||
			strings.EqualFold(tools.PolicyForProfile(profile, def.ID), tools.PolicyDeny) {
			continue
		}
		out = append(out, service)
	}
	return out
}

// servicesUsed are the connected services a turn's tools worked with. One
// Toskar asked by itself doesn't say the person wanted it.
func servicesUsed(used []runlog.ToolUse) []string {
	var out []string
	for _, u := range used {
		if u.Calls <= u.Failures {
			continue
		}
		for _, def := range tools.ConnectedDefinitions() {
			if def.ID != u.ToolID || def.Prefetch {
				continue
			}
			if service := connectedService(def); service != "" && !slices.Contains(out, service) {
				out = append(out, service)
			}
		}
	}
	return out
}

// serviceName is a connected service as people know it.
func (a *App) serviceName(ctx context.Context, id string) string {
	if a.MCP != nil {
		if v, ok := a.MCP.Get(id); ok && v.Name != "" {
			return v.Name
		}
	}
	if a.WebTools != nil {
		if api, err := a.WebTools.Get(ctx, id); err == nil && api.Name != "" {
			return api.Name
		}
	}
	if a.Connectors != nil {
		return a.Connectors.ServiceName(id)
	}
	return id
}

// LearnedServices is what Toskar learned about the services the request's
// person uses.
func (a *App) LearnedServices(ctx context.Context) ([]muninn.ServiceWords, error) {
	list, err := a.Muninn.LearnedServices(ctx)
	for i := range list {
		list[i].Name = a.serviceName(ctx, list[i].Service)
	}
	return list, err
}
