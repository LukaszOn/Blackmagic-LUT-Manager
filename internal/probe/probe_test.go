package probe

import (
	"context"
	"errors"
	"strings"
	"testing"
)

type fakeBackend struct {
	devices          []Device
	enumerationError error
	openError        error
	opened           []string
	enumerated       bool
}

func (b *fakeBackend) Enumerate(context.Context) ([]Device, error) {
	b.enumerated = true
	return b.devices, b.enumerationError
}
func (b *fakeBackend) OpenMetadata(_ context.Context, path string) error {
	b.opened = append(b.opened, path)
	return b.openError
}

func TestProbeOnlyOpensSupportedNonCompositeDevice(t *testing.T) {
	backend := &fakeBackend{devices: []Device{
		{InstanceID: `USB\VID_1EDB&PID_BE89\SERIAL`, Service: "usbccgp", Interfaces: []Interface{{Path: "parent"}}},
		{InstanceID: `USB\VID_1EDB&PID_BE89&MI_00\PORT`, Service: "MicroConverters.NTamd64", Interfaces: []Interface{{Path: "target"}}},
		{InstanceID: `USB\VID_1EDB&PID_BE90\SERIAL2`, Service: "WinUSB", Interfaces: []Interface{{Path: "other_model"}}},
		{InstanceID: `USB\VID_0001&PID_BE89\SERIAL3`, Interfaces: []Interface{{Path: "other_vendor"}}},
		{InstanceID: `PCI\VID_1EDB&PID_BE89\FAKE`, Interfaces: []Interface{{Path: "not_usb"}}},
	}}
	report, err := Run(context.Background(), backend)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(backend.opened, ",") != "target" {
		t.Fatalf("unsafe opened paths: %v", backend.opened)
	}
	if len(report.Devices) != 3 {
		t.Fatalf("devices: %+v", report.Devices)
	}
	if report.Devices[1].TransportStatus != "blocked_driver_transport_unverified" {
		t.Fatal("handle open must not claim USB works")
	}
	if report.Devices[1].Interfaces[0].OpenStatus != "opened_zero_access_and_closed" {
		t.Fatal(report.Devices[1])
	}
	if report.Devices[0].Interfaces[0].OpenStatus != "not_attempted" {
		t.Fatal("must not open composite parent")
	}
	if report.ControlTransfersSent != 0 || !report.ReadOnly {
		t.Fatal("read-only invariant")
	}
}

func TestProbePreservesOpenErrorWithoutClaimingVerifiedTransport(t *testing.T) {
	backend := &fakeBackend{devices: []Device{{InstanceID: `USB\VID_1EDB&PID_BE89\SERIAL`, Service: "WinUSB", Interfaces: []Interface{{Path: "target"}}}}, openError: errors.New("sharing violation")}
	report, err := Run(context.Background(), backend)
	if err != nil {
		t.Fatal(err)
	}
	device := report.Devices[0]
	if device.TransportStatus != "winusb_binding_detected_not_initialized" || device.Interfaces[0].OpenStatus != "failed" || device.Interfaces[0].OpenError != "sharing violation" {
		t.Fatal(device)
	}
}

func TestProbeCancellationAndEnumerationFailure(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	b := &fakeBackend{}
	if _, err := Run(ctx, b); !errors.Is(err, context.Canceled) {
		t.Fatal(err)
	}
	if b.enumerated {
		t.Fatal("enumerated after cancellation")
	}
	b.enumerationError = errors.New("PnP access denied")
	r, err := Run(context.Background(), b)
	if !errors.Is(err, b.enumerationError) || r.Status != "error" {
		t.Fatalf("%+v %v", r, err)
	}
	if len(b.opened) != 0 {
		t.Fatal("opened after failed enumeration")
	}
}

func TestProbeNoDeviceIsNotHardwareSuccess(t *testing.T) {
	r, err := Run(context.Background(), &fakeBackend{})
	if err != nil || r.Status != "no_supported_device" || len(r.Devices) != 0 {
		t.Fatalf("%+v %v", r, err)
	}
}

func TestUSBIDValidation(t *testing.T) {
	for _, id := range []string{`USB\VID_1EDB&PID_BE89\A`, `usb\vid_1edb&pid_be89&mi_00\B`} {
		v, p, ok := ParseUSBID(id)
		if !ok || v != VendorID || p != ProductID {
			t.Fatal(id, v, p, ok)
		}
	}
	for _, id := range []string{`PCI\VID_1EDB&PID_BE89\A`, `USB\VID_1EDB&PID_BE890\A`, `USB\VID_1EDB&PID_BE89`, `USB\VID_1EDB&PID_BE89\`, `prefixUSB\VID_1EDB&PID_BE89\A`} {
		if _, _, ok := ParseUSBID(id); ok {
			t.Fatal("accepted malformed ID:", id)
		}
	}
}
