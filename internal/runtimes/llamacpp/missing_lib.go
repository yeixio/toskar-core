package llamacpp

import (
	"os/exec"
	"regexp"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

// notLoaded is how Linux's loader says a library of llama-server's isn't on
// this computer. The words around the name are in the system's language.
var notLoaded = regexp.MustCompile(`(?m)^\S*llama-server: [^\n]*?\b(lib[\w.+-]+\.so(?:\.\d+)*): `)

// missingLibrary says which library llama-server couldn't start without, or
// is nil when its log names none. A small Linux, such as Ubuntu Server, comes
// without libgomp, which every llama.cpp build needs (#68).
func missingLibrary(logPath string) error {
	m := notLoaded.FindStringSubmatch(tailFile(logPath, 64<<10))
	if m == nil {
		return nil
	}
	if command := installLibrary(m[1], func(name string) bool { _, err := exec.LookPath(name); return err == nil }); command != "" {
		return contracts.Errorf("RUNTIME_LIBRARY_MISSING", map[string]any{"library": m[1], "command": command},
			"llama.cpp can't start, because this computer has no %s. Install it in a terminal with: %s", m[1], command)
	}
	return contracts.Errorf("RUNTIME_LIBRARY_UNKNOWN", map[string]any{"library": m[1]},
		"llama.cpp can't start, because this computer has no %s. Install the package that has it", m[1])
}

// installLibrary is the command that installs a library here, where it's
// known.
func installLibrary(library string, has func(string) bool) string {
	if library != "libgomp.so.1" {
		return ""
	}
	for _, by := range []struct{ program, command string }{
		{"apt-get", "sudo apt-get install libgomp1"},
		{"dnf", "sudo dnf install libgomp"},
		{"zypper", "sudo zypper install libgomp1"},
	} {
		if has(by.program) {
			return by.command
		}
	}
	return ""
}
