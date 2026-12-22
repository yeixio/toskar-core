//go:build !linux && !darwin && !windows

package wake

// KeepAwake does nothing where there's no known way.
func KeepAwake() func() { return func() {} }
