package plugbox

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"runtime"
	"slices"
	"strings"
	"sync"
	"time"
)

// Folder is one the person chose for a plugin.
type Folder struct {
	Path  string `json:"path"`
	Write bool   `json:"write,omitempty"`
}

// CheckFolder refuses what would give a plugin the whole computer, or a way
// around the sandbox.
func CheckFolder(path string) error {
	p := filepath.Clean(path)
	if !filepath.IsAbs(p) {
		return fmt.Errorf("%s needs its whole path, such as /home/you/%s", path, path)
	}
	for _, real := range []string{p, realPath(p)} {
		if slices.Contains([]string{"/", "/proc", "/sys", "/dev", "/run", "/var", "/var/run"}, real) ||
			slices.ContainsFunc([]string{"/proc/", "/sys/", "/dev/", "/run/", "/var/run/"}, func(top string) bool { return strings.HasPrefix(real, top) }) {
			return fmt.Errorf("a plugin can't be given %s. Choose a folder of yours", path)
		}
	}
	return nil
}

// Box is what a plugin's program gets.
type Box struct {
	// Dir is the plugin's own folder, and Data the one it keeps things in.
	Dir, Data string
	// DirWritable is for a program that has to write beside its code.
	DirWritable bool
	Folders     []Folder
	Hosts       []Host
	// Hidden are folders it never sees, also inside one it was given.
	Hidden []string
	// Program is the full path of what to run.
	Program string
	Args    []string
	Env     []string

	OwnPorts []int
	Told     func(addr string, refused bool)
}

var available = sync.OnceValue(func() error {
	if runtime.GOOS != "linux" {
		return fmt.Errorf("there is no sandbox for plugins on this operating system yet")
	}
	exe, err := exec.LookPath("bwrap")
	if err != nil {
		return ErrNoBubblewrap
	}
	// Some systems forbid the namespaces it needs.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, exe, "--unshare-all", "--ro-bind", "/", "/", "--proc", "/proc", "--", "true").CombinedOutput()
	if err != nil {
		return fmt.Errorf("bubblewrap can't make a sandbox on this computer: %s", strings.TrimSpace(string(out)))
	}
	return nil
})

// ErrNoBubblewrap is what's missing on a Linux computer that could have a
// sandbox.
var ErrNoBubblewrap = errors.New("the sandbox for plugins needs bubblewrap (the bwrap command); install it with your package manager, then start Toskar again")

// Available says why there is no sandbox here, or nil when there is one.
func Available() error { return available() }

func realPath(p string) string {
	if r, err := filepath.EvalSymlinks(p); err == nil {
		return r
	}
	return p
}

// system are the folders programs run from, and what they need to know about
// time, fonts, and certificates. None holds anything of the person's.
var system = []string{
	"/usr", "/bin", "/sbin", "/lib", "/lib64", "/lib32", "/nix/store",
	"/etc/alternatives", "/etc/ssl", "/etc/pki", "/etc/ca-certificates", "/etc/crypto-policies",
	"/etc/fonts", "/etc/ld.so.cache", "/etc/localtime", "/etc/mime.types",
}

// certificates are variables naming files a network's own certificates are in.
var certificates = []string{"SSL_CERT_FILE", "SSL_CERT_DIR", "NODE_EXTRA_CA_CERTS", "REQUESTS_CA_BUNDLE"}

// programFolder is what to show of the place a program is installed, so that
// it finds what came with it: all of /opt/node for /opt/node/bin/node, and
// the file alone where the place is shared with other things.
func programFolder(program string) string {
	real := realPath(program)
	const brew = "/home/linuxbrew/.linuxbrew"
	if strings.HasPrefix(real, brew+"/") {
		return brew
	}
	top := filepath.Dir(filepath.Dir(real))
	home, _ := os.UserHomeDir()
	if filepath.Base(filepath.Dir(real)) != "bin" || top == "/" || top == realPath(home) || slices.Contains([]string{".local", ".cargo"}, filepath.Base(top)) {
		return real
	}
	return top
}

func inSystem(path string) bool {
	return slices.ContainsFunc(system, func(dir string) bool { return strings.HasPrefix(path, dir+"/") })
}

const (
	bridgeAt = "/run/toskar/bridge"
	socketAt = "/run/toskar/proxy.sock"
)

// arguments are bubblewrap's. Later ones cover earlier ones.
func (b Box) arguments(self, socket string) []string {
	args := []string{"--unshare-all", "--die-with-parent", "--new-session", "--proc", "/proc", "--dev", "/dev", "--tmpfs", "/tmp"}
	for _, dir := range system {
		args = append(args, "--ro-bind-try", dir, dir)
	}
	for _, kv := range b.Env {
		if k, v, _ := strings.Cut(kv, "="); slices.Contains(certificates, k) && filepath.IsAbs(v) && !inSystem(v) {
			args = append(args, "--ro-bind-try", v, v)
		}
	}
	for _, f := range b.Folders {
		how := "--ro-bind-try"
		if f.Write {
			how = "--bind-try"
		}
		args = append(args, how, f.Path, f.Path)
	}
	for _, dir := range b.Hidden {
		args = append(args, "--tmpfs", dir)
	}
	if strings.HasPrefix(b.Program, b.Dir+"/") {
		// It comes with its own.
	} else if real := programFolder(b.Program); !inSystem(real) {
		args = append(args, "--ro-bind", real, real)
		if b.Program != realPath(b.Program) && !strings.HasPrefix(b.Program, real+"/") {
			args = append(args, "--ro-bind", realPath(b.Program), b.Program)
		}
	}
	own := "--ro-bind"
	if b.DirWritable {
		own = "--bind"
	}
	args = append(args, own, b.Dir, b.Dir, "--bind", b.Data, b.Data)
	if socket != "" {
		args = append(args, "--ro-bind", self, bridgeAt, "--ro-bind", socket, socketAt)
	}
	args = append(args, "--chdir", b.Dir, "--")
	if socket != "" {
		args = append(args, bridgeAt, bridgeArg, socketAt, "--")
	}
	return append(append(args, b.Program), b.Args...)
}

// Command is the command that runs the plugin in its sandbox, and what to
// call once it has ended.
func (b Box) Command() (*exec.Cmd, func(), error) {
	if err := Available(); err != nil {
		return nil, nil, err
	}
	exe, err := exec.LookPath("bwrap")
	if err != nil {
		return nil, nil, err
	}
	end := func() {}
	self, socket := "", ""
	if len(b.Hosts) > 0 {
		if self, err = os.Executable(); err != nil {
			return nil, nil, err
		}
		// A socket's path can't be long, so it isn't in the data folder.
		dir, err := os.MkdirTemp("", "toskar-plugin-")
		if err != nil {
			return nil, nil, err
		}
		socket = filepath.Join(dir, "proxy.sock")
		l, err := net.Listen("unix", socket)
		if err != nil {
			_ = os.RemoveAll(dir)
			return nil, nil, err
		}
		p := NewProxy(b.Hosts, b.OwnPorts, b.Told)
		go p.Serve(l)
		end = func() {
			p.Close()
			_ = os.RemoveAll(dir)
		}
	}
	cmd := exec.Command(exe, b.arguments(realPath(self), socket)...)
	cmd.Dir = b.Dir
	cmd.Env = b.Env
	return cmd, end, nil
}
