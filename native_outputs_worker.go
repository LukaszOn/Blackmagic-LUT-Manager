package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"os/exec"
	"time"

	"lutmanager/internal/metadata"
)

type outputTask struct {
	Version int                    `json:"version"`
	Serial  string                 `json:"serial"`
	Change  *metadata.OutputChange `json:"change,omitempty"`
}
type outputRunner func(context.Context, string, *metadata.OutputChange) (metadata.OutputReport, error)

func decodeOutputTask(ctx context.Context, r io.Reader) (outputTask, error) {
	var task outputTask
	b, err := io.ReadAll(io.LimitReader(r, 4097))
	if err != nil {
		return task, err
	}
	if len(b) > 4096 {
		return task, errors.New("Output command is too large")
	}
	d := json.NewDecoder(bytes.NewReader(b))
	d.DisallowUnknownFields()
	if err = d.Decode(&task); err != nil {
		return task, err
	}
	if d.Decode(new(any)) != io.EOF || task.Version != 1 || task.Serial == "" {
		return task, errors.New("Invalid output command")
	}
	if err = (metadata.Selector{Serial: task.Serial}).Validate(); err != nil {
		return task, err
	}
	if task.Change != nil {
		err = task.Change.Validate(ctx)
	}
	return task, err
}

func runOutputWorker(ctx context.Context, input io.Reader, out, stderr io.Writer, execute outputRunner) int {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	if c, ok := input.(io.ReadCloser); ok {
		stop := context.AfterFunc(ctx, func() { _ = c.Close() })
		defer stop()
	}
	task, err := decodeOutputTask(ctx, input)
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 2
	}
	r, err := execute(ctx, task.Serial, task.Change)
	r.WorkerPID = os.Getpid()
	if e := json.NewEncoder(out).Encode(r); e != nil {
		fmt.Fprintln(stderr, e)
		return 1
	}
	if err != nil {
		fmt.Fprintln(stderr, err)
		return 1
	}
	return 0
}

func nativeOutputsProcess(ctx context.Context, serial string, change *metadata.OutputChange) (metadata.OutputReport, error) {
	ctx, cancel := context.WithTimeout(ctx, 23*time.Second)
	defer cancel()
	self, err := os.Executable()
	if err != nil {
		return metadata.OutputReport{}, err
	}
	task := outputTask{Version: 1, Serial: serial, Change: change}
	data, err := json.Marshal(task)
	if err != nil {
		return metadata.OutputReport{}, err
	}
	if _, err = decodeOutputTask(ctx, bytes.NewReader(data)); err != nil {
		return metadata.OutputReport{}, err
	}
	cmd := exec.CommandContext(ctx, self, "--internal-output-worker")
	hideNativeWorker(cmd)
	cmd.Stdin = bytes.NewReader(data)
	stdout, stderr := &cappedOutput{limit: 1 << 20}, &cappedOutput{limit: 64 << 10}
	cmd.Stdout, cmd.Stderr = stdout, stderr
	cmd.WaitDelay = time.Second
	runErr := cmd.Run()
	var r metadata.OutputReport
	d := json.NewDecoder(bytes.NewReader(stdout.Bytes()))
	d.DisallowUnknownFields()
	if err = d.Decode(&r); err != nil || d.Decode(new(any)) != io.EOF || ctx.Err() != nil || cmd.Process == nil || r.WorkerPID != cmd.Process.Pid || r.Serial != serial || r.SchemaVersion != 1 || r.Mode != "real" {
		return metadata.OutputReport{}, errors.New("The output report is invalid and USB session closure was not confirmed")
	}
	if runErr != nil {
		return r, fmt.Errorf("Read or change outputs: %s", r.Error)
	}
	if err = validateOutputResult(task, r); err != nil {
		r.HandleClosed = false
		r.Outputs = nil
		return r, err
	}
	return r, nil
}

func validateOutputResult(task outputTask, r metadata.OutputReport) error {
	if !r.HandleClosed || r.Error != "" || r.DriverHash != metadata.DriverSHA256 || len(r.DriverAPI) != 2 || r.DriverAPI[0] != 5 || r.DriverAPI[1] != 0 || r.Identity == nil || r.Identity.USBSerial != task.Serial || r.Identity.USBSerialStatus != "read_from_usb_descriptor" || r.Selection == nil || !r.Selection.SnapshotChecked || r.Selection.RequestedSerial != task.Serial || r.Selection.Status != "selected_by_usb_serial" || r.Device == nil || r.Device.InstanceID != r.Selection.SelectedInstanceID {
		return errors.New("Could not confirm device identity or output session closure")
	}
	for _, c := range r.Selection.Candidates {
		if !c.HandleClosed {
			return errors.New("A candidate USB device was left open")
		}
	}
	if r.Device.Description != "Micro Converter BiDirectional SDI/HDMI 12G" || r.Device.Service != "MicroConverters.NTamd64" || r.Device.DriverVersion != "12.2.1.0" {
		return errors.New("Could not confirm the converter model or LUT output driver")
	}
	if r.USBControlAttempts != len(r.Transfers)+r.Selection.USBControlAttempts {
		return errors.New("Unexpected output request count")
	}
	writeRequests := 0
	for _, tr := range r.Transfers {
		if tr.Error != "" {
			return errors.New("The success report contains a transfer error")
		}
		if tr.Request == 4 || tr.Request == 20 {
			return errors.New("The output report contains a disallowed operation")
		}
		if tr.Request == 13 {
			writeRequests++
			if task.Change == nil {
				return errors.New("A write occurred during output readback")
			}
			field := "LutHdmiOutEnable"
			if task.Change.Output == "sdi" {
				field = "LutSdiOutEnable"
			}
			value := "00"
			if task.Change.Enabled {
				value = "01"
			}
			if tr.Field != field || tr.PayloadHex != value || tr.RequestedBytes != 1 || tr.RequestType != "0x40" {
				return errors.New("Raport zapisu dotyczy innego ustawienia")
			}
		}
	}
	if writeRequests != r.SettingWrites {
		return errors.New("Could not confirm the output write count")
	}
	if task.Change == nil {
		if !r.ReadOnly || r.SettingWrites != 0 || r.Change != nil || r.Status != "metadata_read_from_device" {
			return errors.New("The read report contains a write")
		}
		if r.Outputs == nil && r.OutputsError == "" {
			return errors.New("The read report is missing the output state")
		}
		if r.Outputs != nil && len(r.Transfers) != 15 {
			return errors.New("Incomplete output read")
		}
		return nil
	}
	c := task.Change
	if r.ReadOnly || r.Status != "outputs_confirmed" || r.Outputs == nil || r.Before == nil || *r.Before != c.Expected || r.Change == nil || r.Change.Output != c.Output || r.Change.Enabled != c.Enabled || r.Change.Expected != c.Expected || r.Change.Firmware != c.Firmware || !r.Change.ExpiresAt.Equal(c.ExpiresAt) {
		return errors.New("Could not confirm the selected LUT output")
	}
	want := c.Expected
	if c.Output == "hdmi" {
		want.HDMI = c.Enabled
	} else {
		want.SDI = c.Enabled
	}
	writes := 1
	if want == c.Expected {
		writes = 0
	}
	if *r.Outputs != want || r.SettingWrites != writes {
		return errors.New("Output readback or write count differs from the expected result")
	}
	transfers := 15
	if writes == 1 {
		transfers = 24
	}
	if len(r.Transfers) != transfers {
		return errors.New("Incomplete output change sequence")
	}
	foundFirmware := false
	for _, f := range r.Fields {
		if f.Name == "ReleaseVersion" && f.Status == "read_from_device" && f.Value == c.Firmware {
			foundFirmware = true
		}
	}
	if !foundFirmware {
		return errors.New("The write report does not confirm the firmware version")
	}
	return nil
}
