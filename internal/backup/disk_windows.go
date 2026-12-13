//go:build windows

package backup

import (
	"path/filepath"
	"strings"
)

// SameDisk reports whether a and b are on the same drive, and whether it
// could tell (#1581): a backup there is lost with the disk.
func SameDisk(a, b string) (same, known bool) {
	va, vb := filepath.VolumeName(a), filepath.VolumeName(b)
	if va == "" || vb == "" {
		return false, false
	}
	return strings.EqualFold(va, vb), true
}
