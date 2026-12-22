//go:build !linux && !darwin

package crashes

// bootID isn't read here, so only a crash with its trace counts.
func bootID() string { return "" }
