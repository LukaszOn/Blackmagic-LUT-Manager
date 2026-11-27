package metadata

import (
	"context"
	"fmt"
	"strings"
	"time"

	"lutmanager/internal/probe"
)

const interfaceGUID = "{b8719efc-9a7f-400f-b2af-285913fbcecc}"
const DriverSHA256 = "5b05a73b8246463fac6d67147dc7eaa4e16c9b103898583a2d34ec7432f5c1bc"

type Report struct {
	Alias              string           `json:"alias,omitempty"`
	SchemaVersion      int              `json:"schema_version"`
	CapturedAt         time.Time        `json:"captured_at"`
	Mode               string           `json:"mode"`
	ReadOnly           bool             `json:"read_only"`
	Status             string           `json:"status"`
	Device             *probe.Device    `json:"device,omitempty"`
	Selection          *SerialSelection `json:"selection,omitempty"`
	Identity           *Identity        `json:"identity,omitempty"`
	DriverHash         string           `json:"driver_sha256,omitempty"`
	DriverAPI          []uint32         `json:"driver_api_range,omitempty"`
	Fields             []Field          `json:"fields"`
	Transfers          []Transfer       `json:"transfers"`
	USBControlAttempts int              `json:"usb_control_attempts"`
	SettingWrites      int              `json:"setting_writes"`
	Warnings           []string         `json:"warnings"`
	Error              string           `json:"error,omitempty"`
	ErrorCode          uint32           `json:"error_code,omitempty"`
	Outputs            *OutputState     `json:"outputs,omitempty"`
	OutputsError       string           `json:"outputs_error,omitempty"`
}

func selectDevice(devices []probe.Device, instance string) (probe.Device, string, error) {
	var found []probe.Device
	for _, d := range devices {
		vid, pid, ok := probe.ParseUSBID(d.InstanceID)
		if ok && vid == probe.VendorID && pid == probe.ProductID && !strings.EqualFold(d.Service, "usbccgp") && (instance == "" || strings.EqualFold(instance, d.InstanceID)) {
			found = append(found, d)
		}
	}
	if len(found) == 0 {
		return probe.Device{}, "", ErrOffline
	}
	if len(found) > 1 {
		return probe.Device{}, "", ErrAmbiguous
	}
	d := found[0]
	if !strings.EqualFold(d.Service, "MicroConverters.NTamd64") || d.DriverVersion != "12.2.1.0" || d.DriverProvider != "Blackmagic Design" || d.Description != "Micro Converter BiDirectional SDI/HDMI 12G" || !strings.Contains(strings.ToUpper(d.InstanceID), "&MI_00\\") {
		return d, "", fmt.Errorf("model or driver binding does not match the inspected transport; refusing I/O")
	}
	paths := []string{}
	expected := `\\?\` + strings.ReplaceAll(d.InstanceID, `\`, "#") + "#" + interfaceGUID
	for _, i := range d.Interfaces {
		if strings.EqualFold(i.ClassGUID, interfaceGUID) && strings.EqualFold(i.Path, expected) {
			paths = append(paths, i.Path)
		}
	}
	if len(paths) != 1 {
		return d, "", fmt.Errorf("expected one matching Blackmagic device interface, found %d", len(paths))
	}
	return d, paths[0], nil
}

func newMetadataReport() Report {
	return Report{SchemaVersion: 1, CapturedAt: time.Now().UTC(), Mode: "real", ReadOnly: true, Status: "error", Fields: []Field{}, Transfers: []Transfer{}, Warnings: []string{
		"Read-only means no setting or LUT value writes. OUT requests only select the field to read.",
		"Driver returns a fixed buffer size, not the actual USB short-packet length; values may have zero padding.",
		"LutName does not verify LUT contents, size, enabled outputs or the resulting image.",
		"PnP driver version and device ReleaseVersion are separate values.",
	}}
}

func Run(ctx context.Context, instance string) (report Report, result error) {
	report = newMetadataReport()
	defer func() {
		if result != nil {
			report.Error = result.Error()
			report.Status = ErrorStatus(result)
			report.ErrorCode = errorCode(result)
			if report.Device != nil {
				report.Device.TransportStatus = report.Status
			}
		}
	}()
	devices, err := (probe.Native{}).Enumerate(ctx)
	if err != nil {
		return report, err
	}
	d, path, err := selectDevice(devices, instance)
	if err != nil {
		return report, err
	}
	d.VendorID, d.ProductID, d.SupportedModel = "1EDB", "BE89", true
	d.TransportStatus = "not_opened"
	interfaceIndex := 0
	for i := range d.Interfaces {
		if d.Interfaces[i].Path == path {
			interfaceIndex = i
		}
	}
	report.Device = &d
	session, err := openNative(ctx, path)
	if err != nil {
		d.Interfaces[interfaceIndex].OpenStatus = "failed"
		d.Interfaces[interfaceIndex].OpenError = err.Error()
		return report, err
	}
	d.Interfaces[interfaceIndex].OpenStatus = "opened_with_application_lock"
	d.TransportStatus = "opened_reads_unverified"
	defer func() {
		if err := session.Close(); err != nil {
			d.Interfaces[interfaceIndex].OpenStatus = "close_failed"
			d.Interfaces[interfaceIndex].OpenError = err.Error()
			if result == nil {
				result = err
			}
			report.Status = "error"
		} else {
			d.Interfaces[interfaceIndex].OpenStatus = "opened_and_closed_application_lock_released"
		}
	}()
	report.DriverHash = DriverSHA256
	api, err := session.APIVersion(ctx)
	report.DriverAPI = api
	if err != nil {
		return report, err
	}
	report.Fields, report.Transfers, err = NewReader(session).ReadAll(ctx)
	report.USBControlAttempts = len(report.Transfers)
	if err != nil {
		return report, err
	}
	report.Status = "metadata_read_from_device"
	d.TransportStatus = "metadata_reads_verified"
	return report, nil
}
