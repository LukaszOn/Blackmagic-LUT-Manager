package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"lutmanager/internal/library"
	"lutmanager/internal/registry"
	"lutmanager/internal/upload"
	"path/filepath"
	"time"
)

func runPrepareUpload(parent context.Context, args []string, out, stderr io.Writer, runner nativeReadinessRunner) int {
	f := flag.NewFlagSet("devices prepare-upload", flag.ContinueOnError)
	f.SetOutput(stderr)
	profile := f.String("profile", "", "existing local profile")
	alias := f.String("alias", "", "explicit target alias; default is the profile binding")
	root := f.String("config-dir", "", "local data directory")
	timeout := f.Duration("timeout", 15*time.Second, "total deadline, maximum 2m")
	if f.Parse(args) != nil || f.NArg() != 0 || *profile == "" || *timeout <= 0 || *timeout > 2*time.Minute {
		fmt.Fprintln(stderr, "Usage: devices prepare-upload --profile NAME [--alias DEVICE] [--config-dir PATH] [--timeout 15s]")
		return 2
	}
	ctx, cancel := context.WithTimeout(parent, *timeout)
	defer cancel()
	store, err := registry.New(*root)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	binding, err := store.Profile(ctx, *profile)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	target := binding.Device
	if *alias != "" {
		target, err = store.Resolve(ctx, *alias)
		if err != nil {
			fmt.Fprintln(stderr, err)
			return 1
		}
	}
	lib, err := library.New(filepath.Dir(store.Path()))
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	entry, cube, err := lib.LoadCube(ctx, binding.Profile.LUTSHA256)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	plan, err := upload.Prepare(ctx, cube, entry.SourceName)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	task := nativeUploadTask{Version: 1, Serial: target.Serial, Plan: plan.Snapshot()}
	r, err := runner(ctx, task, *timeout)
	if err != nil && r.Error == "" {
		r.Error = err.Error()
		r.Status = "error"
		r.PreflightPassed = false
	}
	// Exact prepared bytes travel over stdin, not a mutable path or command line.
	result := struct {
		Profile      string `json:"profile"`
		Alias        string `json:"alias"`
		SourceSHA256 string `json:"source_sha256"`
		Report       any    `json:"report"`
	}{binding.Profile.Name, target.Alias, entry.SHA256, r}
	if e := json.NewEncoder(out).Encode(result); e != nil {
		fmt.Fprintln(stderr, e)
		return 1
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		if ctx.Err() != nil {
			return 3
		}
		return 1
	}
	return 0
}
