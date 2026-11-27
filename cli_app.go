package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"lutmanager/internal/ipc"
	"lutmanager/internal/registry"
	"path/filepath"
	"time"
)

func runApp(ctx context.Context, args []string, out, errOut io.Writer) int {
	if len(args) == 0 {
		fmt.Fprintln(errOut, "Usage: LUTManager.exe app show|settings|profiles|status|refresh|read --alias NAME|check-profile --name NAME|simulate-profile --name NAME --alias DEVICE|cancel-simulation --alias DEVICE|quit [--config-dir PATH] [--demo]")
		return 2
	}
	f := flag.NewFlagSet("app", flag.ContinueOnError)
	f.SetOutput(errOut)
	root := f.String("config-dir", "", "local data directory")
	demo := f.Bool("demo", false, "demo instance")
	alias := f.String("alias", "", "converter alias")
	name := f.String("name", "", "profile name")
	if f.Parse(args[1:]) != nil || f.NArg() != 0 {
		return 2
	}
	r := ipc.Request{Version: 1, Command: args[0]}
	if r.Command == "simulate-profile" {
		r.Name = *name
		r.Device = *alias
	} else if r.Command == "cancel-simulation" && *name == "" {
		r.Device = *alias
	} else if r.Command == "read" && *name == "" {
		r.Name = *alias
	} else if r.Command == "check-profile" && *alias == "" {
		r.Name = *name
	} else if *alias != "" || *name != "" {
		fmt.Fprintln(errOut, "unexpected selector")
		return 2
	}
	if err := r.Validate(); err != nil {
		fmt.Fprintln(errOut, err)
		return 2
	}
	store, err := registry.New(*root)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 2
	}
	dataRoot := filepath.Dir(store.Path())
	if *demo {
		dataRoot = filepath.Join(dataRoot, "demo")
	}
	ctx, cancel := context.WithTimeout(ctx, 50*time.Second)
	defer cancel()
	reply, err := ipc.Call(ctx, dataRoot, r)
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 4
	}
	if err = json.NewEncoder(out).Encode(reply); err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	return reply.Code
}
func (s *DesktopService) handleIPC(ctx context.Context, r ipc.Request) ipc.Response {
	reply := ipc.Response{Version: 1}
	if err := r.Validate(); err != nil {
		return ipc.Response{Code: 2, Error: err.Error()}
	}
	var result string
	var err error
	switch r.Command {
	case "show":
		s.navigate("devices")
	case "settings", "profiles":
		s.navigate(r.Command)
	case "status":
		result, err = s.Snapshot()
	case "refresh":
		err = s.refresh(ctx)
		if err == nil {
			result, err = s.Snapshot()
		}
	case "read":
		d, e := s.store.Resolve(ctx, r.Name)
		if e != nil {
			err = e
		} else {
			result, err = s.readDevice(ctx, d.Serial)
		}
	case "check-profile":
		result, err = s.CheckProfile(r.Name)
	case "simulate-profile", "cancel-simulation":
		if !s.demo {
			err = fmt.Errorf("Simulation is available only in demo mode. This command performs no USB writes.")
			break
		}
		d, e := s.store.Resolve(ctx, r.Device)
		if e != nil {
			err = e
		} else if r.Command == "simulate-profile" {
			err = s.StartSimulation(r.Name, d.Serial)
		} else {
			err = s.CancelSimulation(d.Serial)
		}
	case "quit":
		if s.quit != nil {
			time.AfterFunc(250*time.Millisecond, s.quit)
		}
	}
	if err != nil {
		reply.Code = 1
		reply.Error = err.Error()
		if ctx.Err() != nil {
			reply.Code = 3
		}
	} else if result != "" {
		reply.Data = json.RawMessage(result)
	}
	return reply
}
