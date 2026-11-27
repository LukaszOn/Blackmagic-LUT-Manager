//go:build !windows

package main

import "os/exec"

func hideNativeWorker(*exec.Cmd) {}
