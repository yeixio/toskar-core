package llamacpp

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/pkg/contracts"
)

func TestMissingLibrary(t *testing.T) {
	log := filepath.Join(t.TempDir(), "llama.log")
	for text, want := range map[string]string{
		"/home/ana/.local/share/toskar/runtimes/llamacpp/llama-server: error while loading shared libraries: libgomp.so.1: cannot open shared object file: No such file or directory\n": "libgomp.so.1",
		"/opt/llama-server: Fehler beim Laden der gemeinsam benutzten Bibliotheken: libstdc++.so.6: Kann die Shared-Object-Datei nicht öffnen\n":                                        "libstdc++.so.6",
		"load_backend: loaded CPU backend from /opt/libggml-cpu-haswell.so\nmain: exiting due to model loading error\n":                                                                 "",
	} {
		if err := os.WriteFile(log, []byte(text), 0o600); err != nil {
			t.Fatal(err)
		}
		err := missingLibrary(log)
		if want == "" {
			if err != nil {
				t.Errorf("%q read as %v", text, err)
			}
			continue
		}
		if err == nil || !strings.Contains(err.Error(), want) {
			t.Errorf("%q read as %v, want %s", text, err, want)
			continue
		}
		if code, _ := contracts.ErrorCode(err); !strings.HasPrefix(code, "RUNTIME_LIBRARY_") {
			t.Errorf("%v has the code %q", err, code)
		}
	}
}

func TestInstallLibrary(t *testing.T) {
	only := func(name string) func(string) bool { return func(n string) bool { return n == name } }
	for _, tc := range []struct{ library, program, want string }{
		{"libgomp.so.1", "apt-get", "sudo apt-get install libgomp1"},
		{"libgomp.so.1", "dnf", "sudo dnf install libgomp"},
		{"libgomp.so.1", "apk", ""},
		{"libother.so.2", "apt-get", ""},
	} {
		if got := installLibrary(tc.library, only(tc.program)); got != tc.want {
			t.Errorf("%s with %s: %q, want %q", tc.library, tc.program, got, tc.want)
		}
	}
}
