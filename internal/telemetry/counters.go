package telemetry

import "strings"

// counterNames names one counter's readings by instance, as in
// "\GPU Adapter Memory(luid_0x0_0xD1E4_phys_0)\Dedicated Usage", from the
// counter's path, whose instance may be a wildcard.
func counterNames(path string, byInstance map[string]float64) map[string]float64 {
	out := map[string]float64{}
	open, end := strings.IndexByte(path, '('), strings.IndexByte(path, ')')
	if open < 0 || end < open {
		return out
	}
	for instance, v := range byInstance {
		out[path[:open+1]+instance+path[end:]] = v
	}
	return out
}
