package runtimes

import (
	"os"
	"reflect"
	"strings"
	"testing"

	"github.com/yeixio/toskar-core/pkg/pluginapi"
)

// docs/runtimes.md tells how to build an adapter without opening the Go
// files, so it has to have every method (#10).
func TestAdapterDocHasEveryMethod(t *testing.T) {
	doc, err := os.ReadFile("../../docs/runtimes.md")
	if err != nil {
		t.Fatal(err)
	}
	of := reflect.TypeFor[pluginapi.Runtime]()
	for i := range of.NumMethod() {
		if name := of.Method(i).Name; !strings.Contains(string(doc), "\n| `"+name+"` |") {
			t.Errorf("docs/runtimes.md has no row for %s", name)
		}
	}
}
