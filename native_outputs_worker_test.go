package main

import (
	"bytes"
	"context"
	"encoding/json"
	"lutmanager/internal/probe"
	"strings"
	"testing"
	"time"

	"lutmanager/internal/metadata"
)

func TestOutputWorkerRejectsUnboundOrMalformedWrites(t *testing.T) {
	for _, input := range []string{`{}`, `{"version":1,"serial":"A","change":{"output":"LutData"}}`, `{"version":1,"serial":"A","extra":true}`, strings.Repeat("x", 4097), `{"version":1,"serial":"A"} {}`} {
		calls := 0
		var out, stderr bytes.Buffer
		code := runOutputWorker(context.Background(), strings.NewReader(input), &out, &stderr, func(context.Context, string, *metadata.OutputChange) (metadata.OutputReport, error) {
			calls++
			return metadata.OutputReport{}, nil
		})
		if code != 2 || calls != 0 {
			t.Fatal("malformed task reached hardware", input)
		}
	}
	c := metadata.OutputChange{Output: "hdmi", Enabled: false, Firmware: "9.0.1", ExpiresAt: time.Now().Add(-time.Second)}
	b, _ := json.Marshal(outputTask{Version: 1, Serial: "A", Change: &c})
	if _, err := decodeOutputTask(context.Background(), bytes.NewReader(b)); err == nil {
		t.Fatal("expired action accepted")
	}
}

func TestOutputResultRejectsWrongTargetAndAdditionalWrites(t *testing.T) {
	c := &metadata.OutputChange{Output: "sdi", Enabled: true, Expected: metadata.OutputState{HDMI: true}, Firmware: "9.0.1", ExpiresAt: time.Now().Add(time.Minute)}
	task := outputTask{Version: 1, Serial: "TARGET", Change: c}
	fixture := func() metadata.OutputReport {
		transfers := make([]metadata.Transfer, 24)
		transfers[17] = metadata.Transfer{Request: 13, Field: "LutSdiOutEnable", PayloadHex: "01", RequestedBytes: 1, RequestType: "0x40"}
		return metadata.OutputReport{Report: metadata.Report{Status: "outputs_confirmed", DriverHash: metadata.DriverSHA256, DriverAPI: []uint32{5, 0}, Device: &probe.Device{InstanceID: "selected", Description: "Micro Converter BiDirectional SDI/HDMI 12G", Service: "MicroConverters.NTamd64", DriverVersion: "12.2.1.0"}, Identity: &metadata.Identity{USBSerial: "TARGET", USBSerialStatus: "read_from_usb_descriptor"}, Selection: &metadata.SerialSelection{RequestedSerial: "TARGET", SelectedInstanceID: "selected", SnapshotChecked: true, Status: "selected_by_usb_serial", Candidates: []metadata.SerialCandidate{{HandleClosed: true}}}, Fields: []metadata.Field{{Name: "ReleaseVersion", Status: "read_from_device", Value: "9.0.1"}}, Transfers: transfers, USBControlAttempts: 24, SettingWrites: 1, Outputs: &metadata.OutputState{HDMI: true, SDI: true}}, Before: &metadata.OutputState{HDMI: true}, Change: c, HandleClosed: true}
	}
	if err := validateOutputResult(task, fixture()); err != nil {
		t.Fatal(err)
	}
	for _, kind := range []string{"serial", "close", "other-output", "extra-write", "truncated", "firmware"} {
		r := fixture()
		switch kind {
		case "serial":
			r.Identity.USBSerial = "OTHER"
		case "close":
			r.HandleClosed = false
		case "other-output":
			r.Transfers[17].Field = "LutName"
		case "extra-write":
			r.Transfers[18] = r.Transfers[17]
		case "truncated":
			r.Transfers = r.Transfers[:18]
		case "firmware":
			r.Fields[0].Value = "unknown"
		}
		if err := validateOutputResult(task, r); err == nil {
			t.Fatal("corrupt report accepted", kind)
		}
	}
}
