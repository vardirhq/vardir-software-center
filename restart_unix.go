//go:build !windows

package main

import (
	"os"
	"syscall"
)

// restart replaces this process with the updated executable at the same path.
// Go opens files close-on-exec, so the instance lock is released.
func restart(path string, env []string) error {
	return syscall.Exec(path, os.Args, env)
}
