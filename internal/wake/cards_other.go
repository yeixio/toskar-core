//go:build !linux && !darwin && !windows

package wake

func physical(name string) bool   { return !virtualName(name) }
func isWireless(name string) bool { return false }
func ready(string) string         { return "" }
