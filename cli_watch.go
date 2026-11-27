package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"lutmanager/internal/availability"
	"lutmanager/internal/registry"
)

func runWatch(ctx context.Context, args []string, out, errOut io.Writer, diagnostic diagnosticRunner) int {
	f := flag.NewFlagSet("devices watch", flag.ContinueOnError)
	f.SetOutput(errOut)
	root := f.String("config-dir", "", "configuration directory override")
	alias := f.String("alias", "", "saved alias; its serial is pinned at startup")
	interval := f.Duration("interval", 2*time.Second, "pause between scans (1s to 1m)")
	timeout := f.Duration("timeout", 15*time.Second, "deadline per scan (maximum 2m)")
	duration := f.Duration("duration", 0, "optional total running time; 0 means until Ctrl+C")
	if err := f.Parse(args); err != nil {
		return 2
	}
	invalid := f.NArg() != 0 || *interval < time.Second || *interval > time.Minute || *timeout <= 0 || *timeout > 2*time.Minute || *duration < 0
	f.Visit(func(flag *flag.Flag) {
		if flag.Value.String() == "" {
			invalid = true
		}
	})
	if *alias != "" && registry.ValidateAlias(*alias) != nil {
		invalid = true
	}
	if invalid {
		fmt.Fprintln(errOut, "invalid watch arguments")
		return 2
	}
	if *duration > 0 {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, *duration)
		defer cancel()
	}
	store, err := registry.New(*root)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	serial := ""
	if *alias != "" {
		d, err := store.Resolve(ctx, *alias)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		serial = d.Serial
	}
	load := func(ctx context.Context) ([]registry.Device, error) {
		devices, err := store.List(ctx)
		if err != nil {
			return nil, err
		}
		if serial == "" {
			return devices, nil
		}
		for _, d := range devices {
			if d.Serial == serial {
				return []registry.Device{d}, nil
			}
		}
		return nil, fmt.Errorf("watched serial is no longer in registry; not selecting another device")
	}
	encoder := json.NewEncoder(out) // one complete JSON object per line, no buffering
	w := availability.Watcher{Load: load, Read: identityStatusReader(diagnostic, *timeout, errOut), Interval: *interval, Timeout: *timeout}
	err = w.Run(ctx, func(s availability.Snapshot) error { return encoder.Encode(s) })
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
		reason := "cancelled"
		if errors.Is(err, context.DeadlineExceeded) {
			reason = "duration_elapsed"
		}
		if err := encoder.Encode(struct {
			Type   string `json:"type"`
			Reason string `json:"reason"`
		}{"watch_stopped", reason}); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		return 0
	}
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	return 0
}
