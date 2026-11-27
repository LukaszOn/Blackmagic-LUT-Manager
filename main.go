package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"io"
	"os"
	"os/exec"
	"os/signal"
	"time"

	"lutmanager/internal/metadata"
	"lutmanager/internal/probe"
)

func main() {
	os.Exit(mainWithContext())
}

func mainWithContext() int {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt)
	defer stop()
	if len(os.Args) == 1 {
		return runDesktop(ctx, nil)
	}
	if os.Args[1] == "gui" {
		return runDesktop(ctx, os.Args[2:])
	}
	attachCLIConsole()
	return run(ctx, os.Args[1:], os.Stdout, os.Stderr)
}

// Native driver calls can block inside Windows. Isolate the read-only probe in a
// child process so the parent can enforce a deadline without leaking handles.
func run(ctx context.Context, args []string, out, errOut io.Writer) int {
	if len(args) == 1 && args[0] == "--internal-output-worker" {
		return runOutputWorker(ctx, os.Stdin, out, errOut, metadata.RunOutputs)
	}
	if len(args) >= 2 && args[0] == "devices" && args[1] == "outputs" {
		f := flag.NewFlagSet("devices outputs", flag.ContinueOnError)
		f.SetOutput(errOut)
		serial := f.String("serial", "", "exact USB serial; read only")
		if f.Parse(args[2:]) != nil || f.NArg() != 0 || *serial == "" {
			return 2
		}
		r, err := nativeOutputsProcess(ctx, *serial, nil)
		_ = json.NewEncoder(out).Encode(r)
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		return 0
	}
	if len(args) > 0 && args[0] == "--internal-native-upload-worker" {
		return runNativeUploadWorkerModes(ctx, args[1:], os.Stdin, out, errOut, metadata.CheckNativeUpload, metadata.RunNativeUploadTest, metadata.PhysicalUploadEnabled())
	}
	if len(args) >= 2 && args[0] == "devices" && args[1] == "prepare-upload" {
		return runPrepareUpload(ctx, args[2:], out, errOut, nativeCheckProcess)
	}
	if len(args) >= 2 && args[0] == "devices" && args[1] == "test-upload" {
		return runTestUpload(ctx, args[2:], out, errOut)
	}
	if len(args) > 0 && args[0] == "app" {
		return runApp(ctx, args[1:], out, errOut)
	}
	if len(args) > 0 && args[0] == "apply" {
		fmt.Fprintln(errOut, "LUT upload is not implemented or enabled; no USB operation was performed.")
		return 5
	}
	if len(args) >= 2 && args[0] == "devices" && args[1] == "watch" {
		return runWatch(ctx, args[2:], out, errOut, nativeDiagnostic)
	}
	if len(args) >= 2 && args[0] == "devices" && args[1] == "status" {
		return runStatus(ctx, args[2:], out, errOut, false, nativeDiagnostic)
	}
	if len(args) > 0 && args[0] == "profiles" {
		return runProfiles(ctx, args[1:], out, errOut)
	}
	if len(args) >= 2 && args[0] == "devices" && (args[1] == "remember" || args[1] == "list" || args[1] == "rename") {
		return runDevicesRegistry(ctx, args[1:], out, errOut)
	}
	if len(args) > 0 && args[0] == "--internal-identity-worker" {
		return runDeviceDiagnostic(ctx, args[1:], out, errOut, true, true)
	}
	if len(args) >= 2 && args[0] == "devices" && args[1] == "identity" {
		return runDeviceDiagnostic(ctx, args[2:], out, errOut, false, true)
	}
	if len(args) > 0 && args[0] == "--internal-read-worker" {
		return runDeviceRead(ctx, args[1:], out, errOut, true)
	}
	if len(args) >= 2 && args[0] == "devices" && args[1] == "read" {
		return runDeviceRead(ctx, args[2:], out, errOut, false)
	}
	if len(args) > 0 && args[0] == "luts" {
		return runLUTs(ctx, args[1:], out, errOut)
	}
	if len(args) == 1 && args[0] == "--internal-probe-worker" {
		report, err := probe.Run(ctx, probe.Native{})
		if err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		encoder := json.NewEncoder(out)
		encoder.SetIndent("", "  ")
		if err := encoder.Encode(report); err != nil {
			fmt.Fprintln(errOut, err)
			return 1
		}
		return 0
	}
	if len(args) < 2 || args[0] != "devices" || args[1] != "probe" {
		fmt.Fprintln(errOut, "LUT Manager — desktop, read-only USB and local LUT library")
		fmt.Fprintln(errOut, "       LUTManager.exe gui [--demo] [--config-dir path]")
		fmt.Fprintln(errOut, "Usage: LUTManager.exe devices probe [--timeout 15s]")
		fmt.Fprintln(errOut, "       LUTManager.exe devices read|identity [--alias name | --serial USB-serial | --device PnP-instance-ID] [--timeout 15s]")
		fmt.Fprintln(errOut, "       LUTManager.exe devices remember [--alias name] [--serial USB-serial]")
		fmt.Fprintln(errOut, "       LUTManager.exe devices list")
		fmt.Fprintln(errOut, "       LUTManager.exe devices status [--alias name] [--timeout 15s]")
		fmt.Fprintln(errOut, "       LUTManager.exe devices watch [--alias name] [--interval 2s] [--timeout 15s] [--duration 0s]")
		fmt.Fprintln(errOut, "       LUTManager.exe profiles status --name name [--timeout 15s]")
		fmt.Fprintln(errOut, "       LUTManager.exe devices rename --alias name --to new-name")
		fmt.Fprintln(errOut, "       LUTManager.exe profiles create --name name --label SDR|HDR --device-alias alias --lut SHA256")
		fmt.Fprintln(errOut, "       LUTManager.exe profiles list | check --name name")
		fmt.Fprintln(errOut, "       LUTManager.exe luts validate --file path.cube")
		fmt.Fprintln(errOut, "       LUTManager.exe luts import --file path.cube [--alias name] [--library-dir path]")
		fmt.Fprintln(errOut, "       LUTManager.exe luts list [--library-dir path]")
		return 2
	}
	flags := flag.NewFlagSet("devices probe", flag.ContinueOnError)
	flags.SetOutput(errOut)
	timeout := flags.Duration("timeout", 15*time.Second, "total probe deadline")
	if err := flags.Parse(args[2:]); err != nil {
		return 2
	}
	if flags.NArg() != 0 || *timeout <= 0 || *timeout > 2*time.Minute {
		fmt.Fprintln(errOut, "timeout must be > 0 and <= 2m; unexpected arguments are not accepted")
		return 2
	}
	ctx, cancel := context.WithTimeout(ctx, *timeout)
	defer cancel()
	self, err := os.Executable()
	if err != nil {
		fmt.Fprintln(errOut, err)
		return 1
	}
	cmd := exec.CommandContext(ctx, self, "--internal-probe-worker")
	cmd.Stdout, cmd.Stderr = out, errOut
	if err := cmd.Run(); err != nil {
		if ctx.Err() != nil {
			fmt.Fprintln(errOut, "probe cancelled:", ctx.Err())
			return 3
		}
		fmt.Fprintln(errOut, "probe failed:", err)
		return 1
	}
	return 0
}
