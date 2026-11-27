package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"lutmanager/internal/metadata"
	"lutmanager/internal/registry"
)

func runDeviceRead(ctx context.Context, args []string, out, errOut io.Writer, worker bool) int {
	return runDeviceDiagnostic(ctx, args, out, errOut, worker, false)
}

func runDeviceDiagnostic(ctx context.Context, args []string, out, errOut io.Writer, worker, identity bool) int {
	command := "devices read"
	if identity {
		command = "devices identity"
	}
	flags := flag.NewFlagSet(command, flag.ContinueOnError)
	flags.SetOutput(errOut)
	timeout := flags.Duration("timeout", 15*time.Second, "total read deadline (maximum 2m)")
	instance := flags.String("device", "", "exact current PnP instance ID; mutually exclusive with --serial")
	serial := flags.String("serial", "", "exact USB serial, case-sensitive; follows the converter across ports")
	alias := flags.String("alias", "", "saved local converter alias")
	configDir := flags.String("config-dir", "", "configuration directory override, only with --alias")
	if err := flags.Parse(args); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *timeout <= 0 || *timeout > 2*time.Minute {
		fmt.Fprintln(errOut, "invalid timeout or unexpected arguments")
		return 2
	}
	selector := metadata.Selector{InstanceID: *instance, Serial: *serial}
	deviceSet, serialSet, aliasSet, configSet := false, false, false, false
	flags.Visit(func(f *flag.Flag) {
		if f.Name == "device" {
			deviceSet = true
		}
		if f.Name == "serial" {
			serialSet = true
		}
		if f.Name == "alias" {
			aliasSet = true
		}
		if f.Name == "config-dir" {
			configSet = true
		}
	})
	if (deviceSet && serialSet) || (aliasSet && (deviceSet || serialSet || *alias == "")) || (deviceSet && *instance == "") || (serialSet && *serial == "") || (configSet && (!aliasSet || *configDir == "")) {
		fmt.Fprintln(errOut, "use one non-empty --device, --serial or --alias selector; --config-dir requires --alias")
		return 2
	}
	if aliasSet {
		if err := registry.ValidateAlias(*alias); err != nil {
			fmt.Fprintln(errOut, err)
			return 2
		}
	}
	if err := selector.Validate(); err != nil {
		fmt.Fprintln(errOut, err)
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	if worker {
		resolvedAlias := ""
		if aliasSet {
			store, err := registry.New(*configDir)
			if err != nil {
				fmt.Fprintln(errOut, err)
				return 1
			}
			d, err := store.Resolve(ctx, *alias)
			if err != nil {
				fmt.Fprintln(errOut, err)
				if ctx.Err() != nil {
					return 3
				}
				return 1
			}
			selector.Serial, resolvedAlias = d.Serial, d.Alias
		}
		var report any
		var status string
		var err error
		if identity {
			r, e := metadata.RunIdentitySelected(ctx, selector)
			r.Alias = resolvedAlias
			report, status, err = r, r.Status, e
		} else {
			r, e := metadata.RunSelected(ctx, selector)
			r.Alias = resolvedAlias
			report, status, err = r, r.Status, e
		}
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		if encodeErr := encoder.Encode(report); encodeErr != nil {
			fmt.Fprintln(errOut, encodeErr)
			return 1
		}
		if err != nil {
			fmt.Fprintln(errOut, err)
			if status == "timeout" || status == "cancelled" {
				return 3
			}
			return 1
		}
		return 0
	}
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	// Give the worker a deadline too. Parent termination is the last resort if
	// a vendor driver does not complete cancellation. This cannot repair a hung
	// kernel driver; no reset or reconfiguration is attempted.
	workerCommand := "--internal-read-worker"
	if identity {
		workerCommand = "--internal-identity-worker"
	}
	workerArgs := []string{workerCommand, "--timeout", timeout.String()}
	if *serial != "" {
		workerArgs = append(workerArgs, "--serial", *serial)
	}
	if *instance != "" {
		workerArgs = append(workerArgs, "--device", *instance)
	}
	if aliasSet {
		workerArgs = append(workerArgs, "--alias", *alias)
		if configSet {
			workerArgs = append(workerArgs, "--config-dir", *configDir)
		}
	}
	cmd := exec.CommandContext(ctx, self, workerArgs...)
	cmd.Stdout, cmd.Stderr = out, errOut
	cmd.WaitDelay = time.Second
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			fmt.Fprintln(errOut, "device read cancelled:", ctx.Err())
			return 3
		}
		fmt.Fprintln(errOut, "device read failed:", err)
		var childErr *exec.ExitError
		if errors.As(err, &childErr) && childErr.ExitCode() == 3 {
			return 3
		}
		return 1
	}
	return 0
}
