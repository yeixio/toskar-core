package huginn

import (
	"context"
	"slices"
	"strings"

	"github.com/yeixio/toskar-core/internal/tools"
)

type usualKey struct{}

// WithUsual carries the connected services this person usually uses for a
// message like this one, the most used first (#192).
func WithUsual(ctx context.Context, services []string) context.Context {
	return context.WithValue(ctx, usualKey{}, services)
}

// WithUsualTools adds the tools of the services the person usually uses for
// this message to those offered, and returns the services with a tool on
// offer. As when a message names a service, one that changes something also
// needs the message to ask for a change, and each still asks as its policy
// says. A tool Toskar calls by itself isn't added: a word that only usually
// means a service is no reason to ask it before the model does.
func WithUsualTools(ctx context.Context, message string, offered, available []string) ([]string, []string) {
	usual, _ := ctx.Value(usualKey{}).([]string)
	var on []string
	for _, service := range usual {
		has := false
		for _, id := range available {
			if !strings.HasPrefix(id, service+".") {
				continue
			}
			if slices.Contains(offered, id) {
				has = true
				continue
			}
			def, known := tools.Lookup(id)
			if !known || def.Prefetch || def.Risk == tools.RiskWrite && !cueAction.MatchString(message) {
				continue
			}
			offered = append(offered, id)
			has = true
		}
		if has {
			on = append(on, service)
		}
	}
	return offered, on
}
