package backup

import (
	"path/filepath"
	"testing"
)

// A folder in the data folder, even one not made yet, is on the same disk.
func TestSameDisk(t *testing.T) {
	data := t.TempDir()
	same, known := SameDisk(filepath.Join(data, "backups", "not-yet"), data)
	if !known || !same {
		t.Errorf("same disk: %v known %v", same, known)
	}
}
