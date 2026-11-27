package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"time"

	"lutmanager/internal/library"
	"lutmanager/internal/profiles"
	"lutmanager/internal/registry"
)

func runProfiles(ctx context.Context, args []string, out, errOut io.Writer) int {
	if len(args) > 0 && args[0] == "status" {
		return runStatus(ctx, args[1:], out, errOut, true, nativeDiagnostic)
	}
	if len(args) == 0 || (args[0] != "create" && args[0] != "list" && args[0] != "check") {
		fmt.Fprintln(errOut, "expected profiles create | list | check (local only; no apply/upload)")
		return 2
	}
	command := args[0]
	f := flag.NewFlagSet("profiles "+command, flag.ContinueOnError)
	f.SetOutput(errOut)
	root := f.String("config-dir", "", "configuration directory override")
	var libRoot, name, label, alias, id string
	if command != "list" {
		f.StringVar(&name, "name", "", "profile name")
		f.StringVar(&libRoot, "library-dir", "", "LUT library directory override")
	}
	if command == "create" {
		f.StringVar(&label, "label", "", "SDR or HDR label")
		f.StringVar(&alias, "device-alias", "", "saved converter alias")
		f.StringVar(&id, "lut", "", "LUT SHA-256 from luts list")
	}
	if err := f.Parse(args[1:]); err != nil {
		return 2
	}
	invalid := f.NArg() != 0
	f.Visit(func(flag *flag.Flag) {
		if flag.Value.String() == "" {
			invalid = true
		}
	})
	if command != "list" && registry.ValidateAlias(name) != nil {
		invalid = true
	}
	if command == "create" && (registry.ValidateProfileInput(name, label, id) != nil || registry.ValidateAlias(alias) != nil) {
		invalid = true
	}
	if invalid {
		fmt.Fprintln(errOut, "invalid profile arguments")
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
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
	var output any
	if command == "list" {
		bindings, err := store.Profiles(ctx)
		if err != nil {
			return fail(err)
		}
		output = struct {
			Status   string                    `json:"status"`
			Profiles []registry.ProfileBinding `json:"profiles"`
		}{"saved_profiles_not_checked", bindings}
	} else {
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
		service := profiles.Service{Store: store, Library: lib}
		if command == "create" {
			p, err := service.Create(ctx, name, label, alias, id)
			if err != nil {
				return fail(err)
			}
			output = struct {
				Status        string           `json:"status"`
				Profile       registry.Profile `json:"profile"`
				SettingWrites int              `json:"setting_writes"`
			}{"profile_saved_locally", p, 0}
		} else {
			checked, err := service.Check(ctx, name)
			if err != nil {
				return fail(err)
			}
			output = checked
		}
	}
	encoder := json.NewEncoder(out)
	encoder.SetIndent("", "  ")
	if err := encoder.Encode(output); err != nil {
		return fail(err)
	}
	return 0
}
