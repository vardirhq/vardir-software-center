package main

import (
	"os"
	"os/exec"
)

// restart starts the updated executable; Windows has no exec, so this process then exits.
func restart(path string, env []string) error {
	cmd := exec.Command(path, os.Args[1:]...)
	cmd.Env, cmd.Stdout, cmd.Stderr = env, os.Stdout, os.Stderr
	return cmd.Start()
}
