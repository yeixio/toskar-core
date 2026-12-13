package backup

import "path/filepath"

func parentOf(p string) string { return filepath.Dir(filepath.Clean(p)) }
