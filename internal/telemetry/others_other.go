//go:build !linux && !windows

package telemetry

import "context"

// ReadOthers can't tell programs apart here: a Mac's chip shares its memory
// with everything, and macOS doesn't say which program uses the GPU.
func ReadOthers(context.Context, []int) (Others, bool) { return Others{}, false }
