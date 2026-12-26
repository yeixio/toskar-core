package plugbox

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"os/signal"
	"syscall"

	"github.com/yeixio/toskar-core/internal/outbound"
)

// bridgeArg starts this program as the bridge instead of as Toskar.
const bridgeArg = "plugin-bridge"

// Bridge runs the bridge and exits, when that is what this process was
// started for. A sandbox with no network has a loopback of its own, which
// nothing here can reach: the bridge is inside it, listens there for the
// plugin's requests, and passes them to the proxy's socket. Every program
// that starts plugins calls it before anything else.
func Bridge() {
	if len(os.Args) > 4 && os.Args[1] == bridgeArg && os.Args[3] == "--" {
		os.Exit(bridge(os.Args[2], os.Args[4:]))
	}
}

func bridge(socket string, argv []string) int {
	fail := func(err error) int {
		fmt.Fprintln(os.Stderr, "plugin sandbox:", err)
		return 125
	}
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return fail(err)
	}
	dial := outbound.Dialer((&net.Dialer{}).DialContext)
	go func() {
		for {
			near, err := l.Accept()
			if err != nil {
				return
			}
			go func() {
				defer near.Close()
				far, err := dial(context.Background(), "unix", socket)
				if err != nil {
					return
				}
				defer far.Close()
				done := make(chan struct{})
				go func() {
					defer close(done)
					_, _ = io.Copy(far, near)
					endWrites(far)
				}()
				_, _ = io.Copy(near, far)
				endWrites(near)
				<-done
			}()
		}
	}()
	cmd := exec.Command(argv[0], argv[1:]...)
	cmd.Stdin, cmd.Stdout, cmd.Stderr = os.Stdin, os.Stdout, os.Stderr
	proxy := "http://" + l.Addr().String()
	// Node.js listens to the usual names only when told to.
	cmd.Env = append(os.Environ(), "NODE_USE_ENV_PROXY=1", "HTTP_PROXY="+proxy, "HTTPS_PROXY="+proxy, "http_proxy="+proxy, "https_proxy="+proxy)
	if err := cmd.Start(); err != nil {
		return fail(err)
	}
	signals := make(chan os.Signal, 1)
	signal.Notify(signals, os.Interrupt, syscall.SIGTERM)
	go func() {
		for s := range signals {
			_ = cmd.Process.Signal(s)
		}
	}()
	err = cmd.Wait()
	var exit *exec.ExitError
	switch {
	case err == nil:
		return 0
	case errors.As(err, &exit) && exit.ExitCode() >= 0:
		return exit.ExitCode()
	}
	return 1
}
