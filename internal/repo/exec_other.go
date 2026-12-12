//go:build !unix

package repo

import "os/exec"

func detach(*exec.Cmd) {}
