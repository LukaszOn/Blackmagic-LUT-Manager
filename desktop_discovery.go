package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"lutmanager/internal/metadata"
	"lutmanager/internal/probe"
	"lutmanager/internal/registry"
)

// Called only under the desktop hardware gate. Enumeration is PnP-only;
// identity/name reads use the same bounded, fail-closed worker as manual reads.
func (s *DesktopService) discover(ctx context.Context, known []registry.Device) error {
	devices, err := s.enumerate(ctx)
	if err != nil {
		return err
	}
	serials := map[string]bool{}
	for _, d := range known {
		serials[d.Serial] = true
	}
	seen := map[string]bool{}
	var failures []error
	for _, d := range devices {
		vid, pid, ok := probe.ParseUSBID(d.InstanceID)
		if !ok || vid != probe.VendorID || pid != probe.ProductID || strings.EqualFold(d.Service, "usbccgp") || seen[strings.ToUpper(d.InstanceID)] {
			continue
		}
		seen[strings.ToUpper(d.InstanceID)] = true
		if err := ctx.Err(); err != nil {
			return err
		}
		one, cancel := context.WithTimeout(ctx, 15*time.Second)
		err := func() error {
			var data, stderr bytes.Buffer
			code := s.diagnostic(one, []string{"--device", d.InstanceID, "--timeout", "15s"}, &data, &stderr, true)
			var id metadata.IdentityReport
			if code != 0 {
				return fmt.Errorf("%s: device identity unavailable: %s", d.Description, strings.TrimSpace(stderr.String()))
			}
			if err := json.Unmarshal(data.Bytes(), &id); err != nil {
				return err
			}
			if id.Mode != "real" || !id.ReadOnly || !id.HandleClosed || id.SettingWrites != 0 || id.Status != "identity_read_from_device" || id.Identity.USBSerialStatus != "read_from_usb_descriptor" || id.Identity.USBSerial == "" {
				return errors.New("Could not confirm the converter's identity")
			}
			serial := id.Identity.USBSerial
			if serials[serial] {
				return nil
			}
			data.Reset()
			stderr.Reset()
			code = s.diagnostic(one, []string{"--serial", serial, "--timeout", "15s"}, &data, &stderr, false)
			var read metadata.Report
			if code != 0 {
				return fmt.Errorf("Odczyt nazwy konwertera: %s", strings.TrimSpace(stderr.String()))
			}
			if err := json.Unmarshal(data.Bytes(), &read); err != nil {
				return err
			}
			if read.Mode != "real" || !read.ReadOnly || read.SettingWrites != 0 || read.Status != "metadata_read_from_device" || read.Identity == nil || read.Identity.USBSerial != serial || read.Selection == nil || read.Selection.Status != "selected_by_usb_serial" || read.Device == nil || read.Device.Description != registry.Model {
				return errors.New("Niepotwierdzony model lub serial konwertera")
			}
			name := ""
			for _, f := range read.Fields {
				if f.Name == "DeviceName" && f.Status == "read_from_device" {
					name = f.Value
				}
			}
			entry, err := s.store.RememberDiscovered(one, serial, name)
			if err != nil {
				return err
			}
			serials[serial] = true
			s.mu.Lock()
			s.reads[serial] = read
			s.mu.Unlock()
			s.record("Wykryto konwerter: "+entry.Alias, nil)
			return nil
		}()
		cancel()
		if err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}
