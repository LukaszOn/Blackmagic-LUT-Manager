package main

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"path/filepath"
	"sync"
	"time"

	"lutmanager/internal/availability"
	"lutmanager/internal/library"
	"lutmanager/internal/metadata"
	"lutmanager/internal/probe"
	"lutmanager/internal/profiles"
	"lutmanager/internal/registry"
	"lutmanager/internal/upload"
)

// DesktopService exposes specific local operations, never arbitrary commands or
// a USB write primitive. The gate serializes every GUI hardware observation.
type DesktopService struct {
	ctx               context.Context
	store             *registry.Store
	lib               *library.Library
	diagnostic        diagnosticRunner
	gate              chan struct{}
	mu                sync.RWMutex
	states            []availability.Status
	reads             map[string]metadata.Report
	activity          []desktopActivity
	auto              bool
	demo              bool
	pickFile          func() (string, error)
	hide              func()
	log               io.Writer
	prefsMu           sync.Mutex
	closeToTray       bool
	language          string
	view              desktopView
	show              func()
	quit              func()
	startupStatus     func() (bool, error)
	startupSet        func(bool) error
	startIPC          func(context.Context) (func(), error)
	stopIPC           func()
	enumerate         func(context.Context) ([]probe.Device, error)
	discoveryError    string
	uploads           map[string]desktopUpload
	simulationCancels map[string]context.CancelFunc
	simulator         *upload.Simulator
	uploader          *upload.Engine
	checkUpload       nativeReadinessRunner
	uploadNative      nativeUploadRunner
	uploadEnabled     bool
	pendingUploads    map[string]preparedDesktopUpload
	uploadBlocked     map[string]bool
	uploadCancels     map[string]context.CancelFunc
	metadataRetryAt   map[string]time.Time
	outputNative      outputRunner
	demoOutputs       map[string]metadata.OutputState
}
type desktopView struct {
	Page     string `json:"page"`
	Sequence uint64 `json:"sequence"`
}
type startupState struct {
	Available bool   `json:"available"`
	Enabled   bool   `json:"enabled"`
	Error     string `json:"error,omitempty"`
}
type desktopActivity struct {
	At      time.Time `json:"at"`
	Message string    `json:"message"`
	Error   bool      `json:"error"`
}
type desktopSnapshot struct {
	Version        string                     `json:"version"`
	Demo           bool                       `json:"demo"`
	Auto           bool                       `json:"auto"`
	ConfigPath     string                     `json:"config_path"`
	Devices        []registry.Device          `json:"devices"`
	States         []availability.Status      `json:"states"`
	LUTs           []desktopLUT               `json:"luts"`
	Trash          []library.TrashEntry       `json:"trash"`
	Profiles       []registry.ProfileBinding  `json:"profiles"`
	Reads          map[string]metadata.Report `json:"reads"`
	Activity       []desktopActivity          `json:"activity"`
	Language       string                     `json:"language"`
	CloseToTray    bool                       `json:"close_to_tray"`
	Startup        startupState               `json:"startup"`
	View           desktopView                `json:"view"`
	DiscoveryError string                     `json:"discovery_error,omitempty"`
	Uploads        map[string]desktopUpload   `json:"uploads"`
	UploadEnabled  bool                       `json:"upload_enabled"`
}

type desktopLUT struct {
	library.Entry
	CubePath string `json:"cube_path"`
}

func newDesktopService(ctx context.Context, root string, demo bool, diagnostic diagnosticRunner) (*DesktopService, error) {
	store, err := registry.New(root)
	if err != nil {
		return nil, err
	}
	lib, err := library.New(filepath.Dir(store.Path()))
	if err != nil {
		return nil, err
	}
	s := &DesktopService{ctx: ctx, store: store, lib: lib, diagnostic: diagnostic, gate: make(chan struct{}, 1), states: []availability.Status{}, reads: map[string]metadata.Report{}, activity: []desktopActivity{}, auto: true, demo: demo, log: io.Discard}
	s.uploads = map[string]desktopUpload{}
	s.simulationCancels = map[string]context.CancelFunc{}
	s.pendingUploads = map[string]preparedDesktopUpload{}
	s.uploadBlocked = map[string]bool{}
	s.uploadCancels = map[string]context.CancelFunc{}
	s.metadataRetryAt = map[string]time.Time{}
	s.demoOutputs = map[string]metadata.OutputState{}
	if demo {
		s.simulator = upload.NewSimulator(60 * time.Millisecond)
		s.uploader = upload.NewEngine(s.simulator.Open)
	}
	prefs, err := store.Preferences(ctx)
	if err != nil {
		return nil, err
	}
	s.auto = prefs.AutoRefresh
	s.closeToTray = prefs.CloseToTray
	s.language, err = store.Language()
	if err != nil {
		s.record("Read display language", err)
	}
	if demo {
		existing, err := store.List(ctx)
		if err != nil {
			return nil, err
		}
		known := make(map[string]bool, len(existing))
		for _, d := range existing {
			known[d.Serial] = true
		}
		for _, d := range []struct{ alias, serial string }{{"Reference monitor", "DEMO-12G-A"}, {"Client preview", "DEMO-12G-B"}} {
			if known[d.serial] {
				continue
			}
			if _, err := store.Remember(ctx, d.alias, d.serial, "BiDirectional SDI/HDMI 12G"); err != nil {
				return nil, err
			}
		}
	}
	return s, nil
}
func jsonResult(v any) (string, error) { b, e := json.Marshal(v); return string(b), e }
func (s *DesktopService) record(message string, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err != nil {
		message += ": " + err.Error()
	}
	s.activity = append([]desktopActivity{{time.Now().UTC(), message, err != nil}}, s.activity...)
	if len(s.activity) > 30 {
		s.activity = s.activity[:30]
	}
	fmt.Fprintf(s.log, "%s %s\n", time.Now().UTC().Format(time.RFC3339), message)
}
func (s *DesktopService) acquire(ctx context.Context) error {
	select {
	case s.gate <- struct{}{}:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}
func (s *DesktopService) Snapshot() (string, error) {
	ctx, cancel := context.WithTimeout(s.ctx, 10*time.Second)
	defer cancel()
	d, err := s.store.List(ctx)
	if err != nil {
		return "", err
	}
	l, err := s.lib.List(ctx)
	if err != nil {
		return "", err
	}
	p, err := s.store.Profiles(ctx)
	if err != nil {
		return "", err
	}
	trash, err := s.lib.Trashed(ctx)
	if err != nil {
		return "", err
	}
	luts := make([]desktopLUT, 0, len(l))
	for _, entry := range l {
		luts = append(luts, desktopLUT{Entry: entry, CubePath: filepath.Join(filepath.Dir(s.store.Path()), "luts", entry.SHA256+".cube")})
	}
	startup := startupState{Available: s.startupStatus != nil}
	if s.startupStatus != nil {
		enabled, e := s.startupStatus()
		startup.Enabled = enabled
		if e != nil {
			startup.Error = e.Error()
		}
	}
	s.mu.RLock()
	defer s.mu.RUnlock()
	return jsonResult(desktopSnapshot{Version: "0.13.3", Language: s.language, Demo: s.demo, Auto: s.auto, ConfigPath: s.store.Path(), Devices: d, States: s.states, LUTs: luts, Trash: trash, Profiles: p, Reads: s.reads, Activity: s.activity, CloseToTray: s.closeToTray, Startup: startup, View: s.view, DiscoveryError: s.discoveryError, Uploads: s.uploads, UploadEnabled: s.uploadEnabled})
}
func (s *DesktopService) Refresh() error {
	return s.refresh(s.ctx)
}
func (s *DesktopService) refresh(parent context.Context) error {
	ctx, cancel := context.WithTimeout(parent, 2*time.Minute)
	defer cancel()
	if err := s.acquire(ctx); err != nil {
		return err
	}
	defer func() { <-s.gate }()
	devices, err := s.store.List(ctx)
	if err != nil {
		s.mu.Lock()
		s.states = []availability.Status{}
		s.reads = map[string]metadata.Report{}
		s.mu.Unlock()
		return err
	}
	states := make([]availability.Status, 0, len(devices))
	if !s.demo && s.enumerate != nil {
		discoveryErr := s.discover(ctx, devices)
		message := ""
		if discoveryErr != nil {
			message = discoveryErr.Error()
		}
		s.mu.Lock()
		changed := message != s.discoveryError
		s.discoveryError = message
		s.mu.Unlock()
		if changed && discoveryErr != nil {
			s.record("Discover converters", discoveryErr)
		}
		devices, err = s.store.List(ctx)
		if err != nil {
			return err
		}
	}
	for i, d := range devices {
		if s.demo {
			state := "online"
			if i > 0 {
				state = "offline"
			}
			states = append(states, availability.Status{Device: d, State: state, ProbeStatus: "demo", CheckedAt: time.Now().UTC()})
			continue
		}
		s.mu.RLock()
		blocked := s.uploadBlocked[d.Serial]
		s.mu.RUnlock()
		if blocked {
			states = append(states, availability.Status{Device: d, State: "unknown", CheckedAt: time.Now().UTC(), Error: "The previous USB operation did not confirm closure. Further operations are blocked for this session."})
			continue
		}
		one, done := context.WithTimeout(ctx, 15*time.Second)
		states = append(states, availability.Check(one, d, identityStatusReader(s.diagnostic, 15*time.Second, io.Discard)))
		done()
	}
	s.mu.Lock()
	for _, st := range states {
		if st.State != "online" {
			delete(s.reads, st.Device.Serial)
			delete(s.metadataRetryAt, st.Device.Serial)
		}
	}
	s.states = states
	s.mu.Unlock()
	return nil
}
func (s *DesktopService) monitor() {
	nextCleanup := time.Time{}
	for {
		if !time.Now().Before(nextCleanup) {
			count, err := s.lib.PurgeExpired(s.ctx)
			if err != nil {
				s.record("Remove expired entries from trash", err)
			} else if count > 0 {
				s.record(fmt.Sprintf("Permanently removed %d expired LUTs", count), nil)
			}
			nextCleanup = time.Now().Add(time.Minute)
		}
		s.mu.RLock()
		enabled := s.auto
		s.mu.RUnlock()
		if enabled {
			if err := s.Refresh(); err != nil && s.ctx.Err() == nil {
				s.record("Refresh devices", err)
			} else {
				s.readMissingMetadata(s.ctx)
			}
		}
		timer := time.NewTimer(3 * time.Second)
		select {
		case <-s.ctx.Done():
			timer.Stop()
			return
		case <-timer.C:
		}
	}
}

// Populate metadata on startup/reconnection, without applying a selected
// profile. Failed metadata reads back off; identity detection keeps polling.
func (s *DesktopService) readMissingMetadata(parent context.Context) {
	ctx, cancel := context.WithTimeout(parent, 25*time.Second)
	defer cancel()
	if err := s.acquire(ctx); err != nil {
		return
	}
	defer func() { <-s.gate }()
	s.mu.RLock()
	serials := []string{}
	for _, st := range s.states {
		read, cached := s.reads[st.Device.Serial]
		// Another client may change or restore flags without a USB reconnect.
		stale := s.outputNative != nil && time.Since(read.CapturedAt) >= 10*time.Second
		if st.State == "online" && (!cached || stale) && !s.uploadBlocked[st.Device.Serial] && !time.Now().Before(s.metadataRetryAt[st.Device.Serial]) {
			serials = append(serials, st.Device.Serial)
		}
	}
	s.mu.RUnlock()
	for _, serial := range serials {
		if ctx.Err() != nil {
			return
		}
		_, err := s.readDeviceLocked(ctx, serial)
		s.mu.Lock()
		if err != nil {
			s.metadataRetryAt[serial] = time.Now().Add(30 * time.Second)
		} else {
			delete(s.metadataRetryAt, serial)
		}
		s.mu.Unlock()
	}
}
func (s *DesktopService) SetLanguage(language string) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := s.store.SetLanguage(s.ctx, language); err != nil {
		return err
	}
	s.language = language
	return nil
}

func (s *DesktopService) displayLanguage() string {
	s.mu.RLock()
	defer s.mu.RUnlock()
	return s.language
}

func (s *DesktopService) SetAuto(enabled bool) error        { return s.setPreference(&enabled, nil) }
func (s *DesktopService) SetCloseToTray(enabled bool) error { return s.setPreference(nil, &enabled) }
func (s *DesktopService) setPreference(auto, tray *bool) error {
	s.prefsMu.Lock()
	defer s.prefsMu.Unlock()
	s.mu.RLock()
	a, t := s.auto, s.closeToTray
	s.mu.RUnlock()
	if auto != nil {
		a = *auto
	}
	if tray != nil {
		t = *tray
	}
	if err := s.store.SetPreferences(s.ctx, a, t); err != nil {
		return err
	}
	s.mu.Lock()
	s.auto, s.closeToTray = a, t
	s.mu.Unlock()
	return nil
}
func (s *DesktopService) SetAutostart(enabled bool) error {
	if s.startupSet == nil {
		return errors.New("Start with Windows is available with the default configuration in real mode")
	}
	s.prefsMu.Lock()
	defer s.prefsMu.Unlock()
	err := s.startupSet(enabled)
	s.record("Zmiana autostartu", err)
	return err
}
func (s *DesktopService) navigate(page string) {
	s.mu.Lock()
	s.view.Page = page
	s.view.Sequence++
	s.mu.Unlock()
	if s.show != nil {
		s.show()
	}
}
func (s *DesktopService) ReadDevice(serial string) (string, error) {
	return s.readDevice(s.ctx, serial)
}
func (s *DesktopService) readDevice(parent context.Context, serial string) (string, error) {
	ctx, cancel := context.WithTimeout(parent, 30*time.Second)
	defer cancel()
	if err := s.acquire(ctx); err != nil {
		return "", err
	}
	defer func() { <-s.gate }()
	return s.readDeviceLocked(ctx, serial)
}

func (s *DesktopService) readDeviceLocked(ctx context.Context, serial string) (string, error) {
	var err error
	s.mu.RLock()
	blocked := s.uploadBlocked[serial]
	s.mu.RUnlock()
	if blocked {
		return "", errors.New("The previous USB operation did not confirm closure")
	}
	devices, err := s.store.List(ctx)
	if err != nil {
		return "", err
	}
	found := false
	for _, d := range devices {
		if d.Serial == serial {
			found = true
		}
	}
	if !found {
		return "", errors.New("The converter is not saved in the app")
	}
	var report metadata.Report
	if s.demo {
		report = metadata.Report{Mode: "demo", Status: "demo", CapturedAt: time.Now().UTC(), Fields: []metadata.Field{{Name: "DeviceName", Value: "Demo converter", Status: "demo"}, {Name: "ReleaseVersion", Value: "Simulation", Status: "demo"}, {Name: "LutName", Value: "Sample Rec.709.cube", Status: "demo"}}}
		s.mu.Lock()
		state, exists := s.demoOutputs[serial]
		if !exists {
			state = metadata.OutputState{HDMI: true}
			s.demoOutputs[serial] = state
		}
		s.mu.Unlock()
		report.Outputs = &state
		if name := s.simulator.Name(serial); name != "" {
			report.Fields[2].Value = name
		}
	} else if s.outputNative != nil {
		var result metadata.OutputReport
		result, err = s.outputNative(ctx, serial, nil)
		report = result.Report
	} else {
		var output, stderr bytes.Buffer
		code := s.diagnostic(ctx, []string{"--serial", serial, "--timeout", "15s"}, &output, &stderr, false)
		if e := json.Unmarshal(output.Bytes(), &report); e != nil {
			err = fmt.Errorf("Read converter: %s", stderr.String())
		} else if code != 0 {
			err = fmt.Errorf("Read converter: %s", report.Error)
		}
	}
	s.mu.Lock()
	delete(s.reads, serial)
	if err == nil {
		if report.CapturedAt.IsZero() {
			report.CapturedAt = time.Now().UTC()
		}
		s.reads[serial] = report
	}
	s.mu.Unlock()
	s.record("Odczyt informacji konwertera", err)
	if err != nil {
		return "", err
	}
	return jsonResult(report)
}
func (s *DesktopService) RememberDevice(serial, alias string) (string, error) {
	if s.demo {
		return "", errors.New("USB discovery is unavailable in demo mode")
	}
	ctx, cancel := context.WithTimeout(s.ctx, 45*time.Second)
	defer cancel()
	if err := s.acquire(ctx); err != nil {
		return "", err
	}
	defer func() { <-s.gate }()
	args := []string{"remember", "--config-dir", filepath.Dir(s.store.Path())}
	if serial != "" {
		args = append(args, "--serial", serial)
	}
	if alias != "" {
		args = append(args, "--alias", alias)
	}
	var out, stderr bytes.Buffer
	code := runRegistry(ctx, args, &out, &stderr, s.diagnostic)
	var err error
	if code != 0 {
		err = fmt.Errorf("Could not save converter: %s", stderr.String())
	}
	s.record("Save converter", err)
	return out.String(), err
}
func (s *DesktopService) RenameDevice(alias, name string) error {
	_, err := s.store.Rename(s.ctx, alias, name)
	s.record("Zmiana lokalnego aliasu", err)
	return err
}
func (s *DesktopService) ImportLUT(alias string) (string, error) {
	if s.pickFile == nil {
		return "", errors.New("File selection is unavailable")
	}
	path, err := s.pickFile()
	// Wails beta.34 exposes its internal Windows cancellation error as text,
	// not an exported sentinel. Match only that exact picker result; real errors
	// and cancellations elsewhere must still reach the caller.
	if path == "" && err != nil && err.Error() == "cancelled by user" {
		return "", nil
	}
	if err != nil {
		return "", err
	}
	if path == "" {
		return "", nil
	}
	ctx, cancel := context.WithTimeout(s.ctx, 30*time.Second)
	defer cancel()
	result, err := s.lib.Import(ctx, path, alias)
	s.record("Import LUT into the library", err)
	if err != nil {
		return "", err
	}
	return jsonResult(result)
}
func (s *DesktopService) CreateProfile(name, label, alias, id string) error {
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	defer cancel()
	_, err := (profiles.Service{Store: s.store, Library: s.lib}).Create(ctx, name, label, alias, id)
	s.record("Save local profile: "+name, err)
	return err
}
func (s *DesktopService) CheckProfile(name string) (string, error) {
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	defer cancel()
	r, err := (profiles.Service{Store: s.store, Library: s.lib}).Check(ctx, name)
	s.record("Check local profile: "+name, err)
	if err != nil {
		return "", err
	}
	return jsonResult(r)
}

func (s *DesktopService) UpdateProfile(oldName, expected, name, label, alias, id string) error {
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	defer cancel()
	_, err := (profiles.Service{Store: s.store, Library: s.lib}).Update(ctx, oldName, expected, name, label, alias, id)
	s.record("Edycja profilu: "+oldName, err)
	return err
}

func (s *DesktopService) DeleteProfile(name, expected string) error {
	err := s.store.DeleteProfile(s.ctx, name, expected)
	s.record("Delete profile: "+name, err)
	return err
}

func (s *DesktopService) TrashLUT(id string) error {
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	defer cancel()
	err := s.lib.Trash(ctx, id)
	s.record("Przeniesienie LUT-a do kosza", err)
	return err
}
func (s *DesktopService) RestoreLUT(id string) error {
	ctx, cancel := context.WithTimeout(s.ctx, 15*time.Second)
	defer cancel()
	err := s.lib.Restore(ctx, id)
	s.record("Restore LUT from trash", err)
	return err
}
func (s *DesktopService) HideWindow() {
	if s.hide != nil {
		s.hide()
	}
}
