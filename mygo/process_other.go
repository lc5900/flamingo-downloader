//go:build !windows

package main

import "os/exec"

func hideEngineConsole(*exec.Cmd) {}
