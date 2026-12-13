//go:build !windows

package backup

import (
	"os"
	"syscall"
)

// device is the disk path is on, from its nearest folder that exists.
func device(path string) (uint64, bool) {
	for p := path; ; {
		if info, err := os.Stat(p); err == nil {
			if st, ok := info.Sys().(*syscall.Stat_t); ok {
				return uint64(st.Dev), true //nolint:unconvert // Dev is int32 on some systems
			}
			return 0, false
		}
		parent := parentOf(p)
		if parent == p {
			return 0, false
		}
		p = parent
	}
}

// SameDisk reports whether a and b are on the same disk, and whether it
// could tell (#1581): a backup there is lost with the disk.
func SameDisk(a, b string) (same, known bool) {
	da, okA := device(a)
	db, okB := device(b)
	if !okA || !okB {
		return false, false
	}
	return da == db, true
}
