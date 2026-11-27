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

	"lutmanager/internal/metadata"
	"lutmanager/internal/registry"
)

type diagnosticRunner func(context.Context, []string, io.Writer, io.Writer, bool) int

func runDevicesRegistry(ctx context.Context, args []string, out, errOut io.Writer) int {
	return runRegistry(ctx, args, out, errOut, func(ctx context.Context, args []string, out, errOut io.Writer, identity bool) int {
		return runDeviceDiagnostic(ctx, args, out, errOut, false, identity)
	})
}

func runRegistry(ctx context.Context, args []string, out, errOut io.Writer, diagnostic diagnosticRunner) int {
	if len(args) == 0 {
		return 2
	}
	command := args[0]
	f := flag.NewFlagSet("devices "+command, flag.ContinueOnError)
	f.SetOutput(errOut)
	root := f.String("config-dir", "", "override local configuration directory")
	var alias, serial, to string
	if command == "remember" || command == "rename" {
		f.StringVar(&alias, "alias", "", "local alias; remember defaults to original device name")
	}
	if command == "remember" {
		f.StringVar(&serial, "serial", "", "USB serial; omit to discover the only connected converter")
	}
	if command == "rename" {
		f.StringVar(&to, "to", "", "new local alias")
	}
	timeout := f.Duration("timeout", 15*time.Second, "operation deadline (maximum 2m)")
	if err := f.Parse(args[1:]); err != nil {
		return 2
	}
	invalid := f.NArg() != 0 || *timeout <= 0 || *timeout > 2*time.Minute
	f.Visit(func(flag *flag.Flag) {
		if flag.Value.String() == "" {
			invalid = true
		}
	})
	if command != "list" && command != "remember" && command != "rename" {
		invalid = true
	}
	if command == "rename" && (alias == "" || to == "") {
		invalid = true
	}
	if alias != "" && registry.ValidateAlias(alias) != nil || to != "" && registry.ValidateAlias(to) != nil {
		invalid = true
	}
	if err := (metadata.Selector{Serial: serial}).Validate(); err != nil {
		invalid = true
	}
	if invalid {
		fmt.Fprintln(errOut, "invalid arguments for devices "+command)
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	fail := func(err error) int {
		fmt.Fprintln(errOut, err)
		if ctx.Err() != nil || errors.Is(err, context.DeadlineExceeded) || errors.Is(err, context.Canceled) {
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
	// Validate an existing config before USB. Corrupt/newer schemas never reset.
	if _, err := store.List(ctx); err != nil {
		return fail(err)
	}
	var output any
	switch command {
	case "list":
		devices, err := store.List(ctx)
		if err != nil {
			return fail(err)
		}
		output = struct {
			ConfigPath string            `json:"config_path"`
			Status     string            `json:"status"`
			Devices    []registry.Device `json:"devices"`
		}{store.Path(), "saved_devices_not_probed", devices}
	case "rename":
		d, err := store.Rename(ctx, alias, to)
		if err != nil {
			return fail(err)
		}
		output = struct {
			ConfigPath string          `json:"config_path"`
			Status     string          `json:"status"`
			Device     registry.Device `json:"device"`
		}{store.Path(), "local_alias_renamed", d}
	case "remember":
		var discovery *metadata.IdentityReport
		if serial == "" {
			var data bytes.Buffer
			if code := diagnostic(ctx, []string{"--timeout", timeout.String()}, &data, errOut, true); code != 0 {
				return code
			}
			var identity metadata.IdentityReport
			if err := json.Unmarshal(data.Bytes(), &identity); err != nil {
				return fail(err)
			}
			if identity.Mode != "real" || identity.Status != "identity_read_from_device" || identity.Identity.USBSerial == "" || !identity.HandleClosed {
				return fail(fmt.Errorf("identity discovery was not confirmed on hardware"))
			}
			serial, discovery = identity.Identity.USBSerial, &identity
		}
		// Reuse fail-closed serial selection, including duplicate/unknown peers.
		var data bytes.Buffer
		if code := diagnostic(ctx, []string{"--serial", serial, "--timeout", timeout.String()}, &data, errOut, false); code != 0 {
			return code
		}
		var read metadata.Report
		if err := json.Unmarshal(data.Bytes(), &read); err != nil {
			return fail(err)
		}
		if read.Mode != "real" || read.Status != "metadata_read_from_device" || read.Identity == nil || read.Identity.USBSerial != serial || read.Selection == nil || read.Selection.Status != "selected_by_usb_serial" || read.Device == nil || read.Device.Description != registry.Model {
			return fail(fmt.Errorf("serial/name verification failed; registry unchanged"))
		}
		name := ""
		for _, field := range read.Fields {
			if field.Name == "DeviceName" && field.Status == "read_from_device" {
				name = field.Value
			}
		}
		if name == "" {
			return fail(fmt.Errorf("missing original device name; registry unchanged"))
		}
		if alias == "" {
			alias = name
		}
		d, err := store.Remember(ctx, alias, serial, name)
		if err != nil {
			return fail(err)
		}
		output = struct {
			ConfigPath   string                   `json:"config_path"`
			Status       string                   `json:"status"`
			Device       registry.Device          `json:"device"`
			Discovery    *metadata.IdentityReport `json:"discovery,omitempty"`
			Verification metadata.Report          `json:"verification"`
		}{store.Path(), "device_remembered_locally", d, discovery, read}
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(output); err != nil {
		return fail(err)
	}
	return 0
}
