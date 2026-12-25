package qa

import (
	"go/ast"
	"go/parser"
	"go/token"
	"io/fs"
	"path/filepath"
	"strings"
	"testing"
)

// ungatedDials are the files that open a connection without the gate in
// internal/outbound, and why that's right.
var ungatedDials = map[string]string{
	"internal/api/ollama_port.go":            "asks whether Ollama listens on this computer",
	"internal/connectors/reolink_gateway.go": "asks whether reolink-cli's gateway listens on this computer",
	"internal/portmap/pmp.go":                "asks the router for a port, which Router.Map refuses first",
	"internal/portmap/upnp.go":               "asks the router for a port, which Router.Map refuses first",
	"internal/wake/wake.go":                  "wakes a computer, which Send refuses first",
	"internal/runtimes/mlx/mlx.go":           "talks to the MLX server on this computer",
}

// TestEveryDialIsGated keeps "Nothing leaves this computer" true (#232): a
// file that dials, or builds a transport that does, names internal/outbound,
// or is listed above with why it needn't. Clients without a transport of
// their own use http.DefaultTransport, which outbound.Install gates.
func TestEveryDialIsGated(t *testing.T) {
	root := filepath.Join("..", "..")
	dials := map[string]bool{
		"net.Dial": true, "net.DialTimeout": true, "net.DialUDP": true, "net.DialTCP": true, "net.DialIP": true, "net.Dialer": true,
		"net.ListenUDP": true, "net.ListenPacket": true,
		"tls.Dial": true, "tls.DialWithDialer": true, "tls.Dialer": true, "http.Transport": true,
		"websocket.Dial": true, "websocket.DialConfig": true, "smtp.Dial": true, "smtp.SendMail": true,
	}
	used := map[string]bool{}
	err := filepath.WalkDir(filepath.Join(root, "internal"), func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.IsDir() {
			if d.Name() == "testdata" || d.Name() == "screenshot" || d.Name() == "outbound" {
				return filepath.SkipDir
			}
			return nil
		}
		if !strings.HasSuffix(path, ".go") || strings.HasSuffix(path, "_test.go") {
			return nil
		}
		f, err := parser.ParseFile(token.NewFileSet(), path, nil, parser.SkipObjectResolution)
		if err != nil {
			return err
		}
		dial, gated := "", false
		ast.Inspect(f, func(n ast.Node) bool {
			// *http.Transport as a type builds nothing.
			if star, ok := n.(*ast.StarExpr); ok {
				if _, ok := star.X.(*ast.SelectorExpr); ok {
					return false
				}
			}
			sel, ok := n.(*ast.SelectorExpr)
			if !ok {
				return true
			}
			if pkg, ok := sel.X.(*ast.Ident); ok {
				if pkg.Name == "outbound" {
					gated = true
				} else if name := pkg.Name + "." + sel.Sel.Name; dials[name] {
					dial = name
				}
			}
			return true
		})
		rel, _ := filepath.Rel(root, path)
		rel = filepath.ToSlash(rel)
		if dial == "" {
			return nil
		}
		if ungatedDials[rel] != "" {
			used[rel] = true
		} else if !gated {
			t.Errorf("%s uses %s without the gate that keeps everything on this computer when asked to: wrap it with outbound.Dialer or outbound.Transport, or say in ungatedDials why it needn't", rel, dial)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	for rel := range ungatedDials {
		if !used[rel] {
			t.Errorf("%s no longer dials; take it out of ungatedDials", rel)
		}
	}
}
