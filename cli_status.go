package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"lutmanager/internal/availability"
	"lutmanager/internal/library"
	"lutmanager/internal/metadata"
	"lutmanager/internal/profiles"
	"lutmanager/internal/registry"
)

func nativeDiagnostic(ctx context.Context, args []string, out, errOut io.Writer, identity bool) int {
	return runDeviceDiagnostic(ctx, args, out, errOut, false, identity)
}

func runStatus(ctx context.Context, args []string, out, errOut io.Writer, profile bool, diagnostic diagnosticRunner) int {
	f := flag.NewFlagSet("status", flag.ContinueOnError)
	f.SetOutput(errOut)
	root := f.String("config-dir", "", "configuration directory override")
	timeout := f.Duration("timeout", 15*time.Second, "total status deadline (maximum 2m)")
	var name, alias, libRoot string
	if profile {
		f.StringVar(&name, "name", "", "saved profile name")
		f.StringVar(&libRoot, "library-dir", "", "LUT library directory override")
	} else {
		f.StringVar(&alias, "alias", "", "saved alias; omit to check all saved converters sequentially")
	}
	if err := f.Parse(args); err != nil {
		return 2
	}
	invalid := f.NArg() != 0 || *timeout <= 0 || *timeout > 2*time.Minute
	f.Visit(func(flag *flag.Flag) {
		if flag.Value.String() == "" {
			invalid = true
		}
	})
	if profile && registry.ValidateAlias(name) != nil || alias != "" && registry.ValidateAlias(alias) != nil {
		invalid = true
	}
	if invalid {
		fmt.Fprintln(errOut, "invalid status arguments")
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	fail := func(err error) int {
		fmt.Fprintln(errOut, err)
		if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) {
			return 3
		}
		return 1
	}
	if err := ctx.Err(); err != nil {
		return fail(err)
	}
	store, err := registry.New(*root)
	if err != nil {
		return fail(err)
	}
	read := identityStatusReader(diagnostic, *timeout, errOut)
	var output any
	code := 0
	if profile {
		if libRoot == "" {
			libRoot, err = library.DefaultRoot()
			if err != nil {
				return fail(err)
			}
		}
		lib, err := library.New(libRoot)
		if err != nil {
			return fail(err)
		}
		s, err := (profiles.Service{Store: store, Library: lib}).Status(ctx, name, read)
		if err != nil {
			return fail(err)
		}
		output, code = s, s.Connection.ExitCode()
	} else {
		var devices []registry.Device
		if alias != "" {
			d, err := store.Resolve(ctx, alias)
			if err != nil {
				return fail(err)
			}
			devices = []registry.Device{d}
		} else {
			devices, err = store.List(ctx)
			if err != nil {
				return fail(err)
			}
		}
		states := make([]availability.Status, 0, len(devices))
		for _, d := range devices {
			s := availability.Check(ctx, d, read)
			states = append(states, s)
			if c := s.ExitCode(); c > code {
				code = c
			}
		}
		output = struct {
			Status  string                `json:"status"`
			Devices []availability.Status `json:"devices"`
		}{"device_status_snapshot", states}
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(output); err != nil {
		return fail(err)
	}
	return code
}

func identityStatusReader(diagnostic diagnosticRunner, timeout time.Duration, errOut io.Writer) availability.Reader {
	return func(ctx context.Context, serial string) (metadata.IdentityReport, error) {
		var data bytes.Buffer
		code := diagnostic(ctx, []string{"--serial", serial, "--timeout", timeout.String()}, &data, errOut, true)
		var report metadata.IdentityReport
		if ctx.Err() != nil {
			return report, ctx.Err()
		}
		if code == 3 {
			return report, context.DeadlineExceeded
		}
		if err := json.Unmarshal(data.Bytes(), &report); err != nil {
			return report, fmt.Errorf("invalid identity worker output: %w", err)
		}
		if code != 0 {
			return report, fmt.Errorf("identity observation failed (exit %d): %s", code, report.Error)
		}
		return report, nil
	}
}
