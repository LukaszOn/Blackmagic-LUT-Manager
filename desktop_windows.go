//go:build windows

package main

import (
	"bytes"
	"context"
	"crypto/sha256"
	"embed"
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"log/slog"
	"lutmanager/internal/ipc"
	"lutmanager/internal/metadata"
	"lutmanager/internal/probe"
	"lutmanager/internal/registry"
	"lutmanager/internal/startup"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"github.com/wailsapp/wails/v3/pkg/application"
	"github.com/wailsapp/wails/v3/pkg/events"
)

//go:embed all:frontend/dist
var desktopAssets embed.FS

func desktopText(language, english, polish string) string {
	if language == "pl" {
		return polish
	}
	return english
}

func runDesktop(parent context.Context, args []string) int {
	f := flag.NewFlagSet("gui", flag.ContinueOnError)
	root := f.String("config-dir", "", "local data directory")
	demo := f.Bool("demo", false, "isolated demo, no USB")
	background := f.Bool("background", false, "start hidden in tray")
	if f.Parse(args) != nil || f.NArg() != 0 {
		return 2
	}
	if *root == "" {
		base, err := os.UserCacheDir()
		if err != nil {
			return 1
		}
		*root = filepath.Join(base, "LUTManager")
		if *demo {
			*root = filepath.Join(*root, "demo")
		}
	} else if *demo {
		*root = filepath.Join(*root, "demo")
	}
	ctx, cancel := context.WithCancel(parent)
	defer cancel()
	s, err := newDesktopService(ctx, *root, *demo, nativeDiagnostic)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		return 1
	}
	if !*demo {
		s.enumerate = (probe.Native{}).Enumerate
		s.checkUpload = nativeCheckProcess
		s.uploadNative = nativeUploadProcess
		s.uploadEnabled = metadata.PhysicalUploadEnabled()
		s.outputNative = nativeOutputsProcess
	}
	logDir := filepath.Join(*root, "logs")
	if err := os.MkdirAll(logDir, 0700); err != nil {
		return 1
	}
	logPath := filepath.Join(logDir, "desktop.log")
	if st, e := os.Stat(logPath); e == nil && st.Size() > 2<<20 {
		_ = os.Rename(logPath, logPath+".previous")
	}
	logFile, err := os.OpenFile(logPath, os.O_CREATE|os.O_APPEND|os.O_WRONLY, 0600)
	if err != nil {
		return 1
	}
	defer logFile.Close()
	s.log = logFile
	defaults, _ := registry.New("")
	if !*demo && strings.EqualFold(s.store.Path(), defaults.Path()) {
		exe, e := os.Executable()
		if e != nil {
			return 1
		}
		s.startupStatus = func() (bool, error) { return startup.Status(exe) }
		s.startupSet = func(enabled bool) error { return startup.Set(exe, enabled) }
	}
	var window *application.WebviewWindow
	show := func() {
		if window != nil {
			window.Show()
			window.Focus()
		}
	}
	user, _ := os.UserHomeDir()
	key := sha256.Sum256([]byte(user + "|" + s.store.Path()))
	app := application.New(application.Options{
		Name: "Blackmagic LUT Manager", Description: "Blackmagic converter library and profiles", Icon: desktopIcon(),
		Services:       []application.Service{application.NewService(s)},
		Assets:         application.AssetOptions{Handler: application.AssetFileServerFS(desktopAssets)},
		Logger:         slog.New(slog.NewTextHandler(logFile, &slog.HandlerOptions{Level: slog.LevelWarn})),
		OnShutdown:     cancel,
		SingleInstance: &application.SingleInstanceOptions{UniqueID: fmt.Sprintf("lutmanager-%x", key[:12]), OnSecondInstanceLaunch: func(application.SecondInstanceData) { show() }},
	})
	title := "Blackmagic LUT Manager"
	if *demo {
		title += " — DEMO"
	}
	window = app.Window.NewWithOptions(application.WebviewWindowOptions{Title: title, Width: 1040, Height: 740, MinWidth: 920, MinHeight: 640, BackgroundColour: application.NewRGB(20, 23, 28), URL: "/", Hidden: *background})
	s.show = show
	s.quit = func() { app.Quit() }
	window.RegisterHook(events.Common.WindowClosing, func(e *application.WindowEvent) {
		s.mu.RLock()
		hide := s.closeToTray
		s.mu.RUnlock()
		if hide {
			e.Cancel()
			window.Hide()
		}
	})
	s.startIPC = func(ctx context.Context) (func(), error) {
		server, err := ipc.Listen(ctx, filepath.Dir(s.store.Path()), s.handleIPC)
		if err != nil {
			return nil, err
		}
		return server.Close, nil
	}
	s.pickFile = func() (string, error) {
		return app.Dialog.OpenFile().SetTitle(desktopText(s.displayLanguage(), "Import a 33 × 33 × 33 LUT", "Importuj LUT 33 × 33 × 33")).AddFilter("3D LUT (*.cube)", "*.cube").AttachToWindow(window).PromptForSingleSelection()
	}
	s.hide = func() { window.Hide() }
	tray := app.SystemTray.New()
	tray.SetIcon(desktopIcon())
	tray.SetTooltip("Blackmagic LUT Manager")
	tray.OnClick(show)
	menu := app.NewMenu()
	language := s.displayLanguage()
	menu.Add(desktopText(language, "Show Blackmagic LUT Manager", "Pokaż LUT Manager")).OnClick(func(*application.Context) { show() })
	menu.Add(desktopText(language, "Profiles", "Profile")).OnClick(func(*application.Context) { s.navigate("profiles") })
	menu.Add(desktopText(language, "Settings", "Ustawienia")).OnClick(func(*application.Context) { s.navigate("settings") })
	menu.Add(desktopText(language, "Refresh device status", "Odśwież statusy")).OnClick(func(*application.Context) { go func() { s.record("Refresh from the system tray", s.Refresh()) }() })
	menu.AddSeparator()
	menu.Add(desktopText(language, "Quit", "Zakończ")).OnClick(func(*application.Context) { app.Quit() })
	tray.SetMenu(menu)
	// Read the latest local profiles when the menu opens; no cached device state
	// is interpreted as an applied profile and these actions never upload.
	tray.OnRightClick(func() {
		go func() {
			entries, err := s.store.Profiles(s.ctx)
			sort.Slice(entries, func(i, j int) bool { return entries[i].Profile.UpdatedAt.After(entries[j].Profile.UpdatedAt) })
			application.InvokeAsync(func() {
				language := s.displayLanguage()
				menu.Clear()
				menu.Add(desktopText(language, "Show Blackmagic LUT Manager", "Pokaż LUT Manager")).OnClick(func(*application.Context) { show() })
				menu.Add(desktopText(language, "Profiles", "Profile")).OnClick(func(*application.Context) { s.navigate("profiles") })
				recent := menu.AddSubmenu(desktopText(language, "Recent profiles · Check file", "Ostatnie profile — sprawdź plik"))
				if err != nil {
					recent.Add(desktopText(language, "Could not read profiles", "Nie można odczytać profili")).SetEnabled(false)
				} else if len(entries) == 0 {
					recent.Add(desktopText(language, "No saved profiles", "Brak zapisanych profili")).SetEnabled(false)
				}
				for _, entry := range entries[:min(5, len(entries))] {
					name := entry.Profile.Name
					recent.Add(name).OnClick(func(*application.Context) { s.navigate("profiles"); go func() { _, _ = s.CheckProfile(name) }() })
				}
				menu.Add(desktopText(language, "Settings", "Ustawienia")).OnClick(func(*application.Context) { s.navigate("settings") })
				menu.Add(desktopText(language, "Refresh device status", "Odśwież statusy")).OnClick(func(*application.Context) { go func() { s.record("Refresh from the system tray", s.Refresh()) }() })
				menu.AddSeparator()
				menu.Add(desktopText(language, "Quit", "Zakończ")).OnClick(func(*application.Context) { app.Quit() })
				tray.SetMenu(menu)
				tray.ShowMenu()
			})
		}()
	})
	if err := app.Run(); err != nil {
		s.record("Start the app", err)
		return 1
	}
	return 0
}

// Wails only starts services for the primary instance, preventing a second
// launch from briefly starting another USB poller before it hands off its window.
func (s *DesktopService) ServiceStartup(ctx context.Context, _ application.ServiceOptions) error {
	s.ctx = ctx
	if s.startIPC != nil {
		stop, err := s.startIPC(ctx)
		if err != nil {
			return fmt.Errorf("local IPC: %w", err)
		}
		s.stopIPC = stop
	}
	go s.monitor()
	return nil
}
func (s *DesktopService) ServiceShutdown() error {
	if s.stopIPC != nil {
		s.stopIPC()
	}
	return nil
}

// Small geometric RGB monitor mark, generated locally without external assets.
func desktopIcon() []byte {
	im := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			c := color.RGBA{28, 33, 41, 255}
			if x >= 10 && x < 54 && y >= 14 && y < 45 {
				c = color.RGBA{237, 182, 76, 255}
			}
			if x >= 14 && x < 50 && y >= 18 && y < 41 {
				c = color.RGBA{28, 33, 41, 255}
				if y >= 25 && y < 34 {
					switch {
					case x < 26:
						c = color.RGBA{209, 97, 104, 255}
					case x < 38:
						c = color.RGBA{103, 174, 149, 255}
					default:
						c = color.RGBA{113, 151, 211, 255}
					}
				}
			}
			if y >= 49 && y < 53 && x >= 23 && x < 41 {
				c = color.RGBA{237, 182, 76, 255}
			}
			im.SetRGBA(x, y, c)
		}
	}
	var b bytes.Buffer
	_ = png.Encode(&b, im)
	return b.Bytes()
}

// GUI-subsystem binary retains redirected pipes for CLI/USB workers. Attach to
// the invoking terminal only if Windows did not provide an output handle.
func attachCLIConsole() {
	k := syscall.NewLazyDLL("kernel32.dll")
	h, _, _ := k.NewProc("GetStdHandle").Call(uintptr(^uint32(10)))
	if h != 0 && h != ^uintptr(0) {
		return
	}
	ok, _, _ := k.NewProc("AttachConsole").Call(uintptr(^uint32(0)))
	if ok == 0 {
		return
	}
	stdout, _, _ := k.NewProc("GetStdHandle").Call(uintptr(^uint32(10)))
	stderr, _, _ := k.NewProc("GetStdHandle").Call(uintptr(^uint32(11)))
	os.Stdout = os.NewFile(stdout, "stdout")
	os.Stderr = os.NewFile(stderr, "stderr")
}
