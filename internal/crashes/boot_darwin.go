package crashes

import "golang.org/x/sys/unix"

// bootID names this start of the computer.
func bootID() string {
	id, err := unix.Sysctl("kern.bootsessionuuid")
	if err != nil {
		return ""
	}
	return id
}
