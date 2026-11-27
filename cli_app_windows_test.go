package main

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"lutmanager/internal/ipc"
	"path/filepath"
	"testing"
)

func TestAppIPCRoutesToServiceAndNeverApplies(t *testing.T) {
	root := t.TempDir()
	s, err := newDesktopService(context.Background(), root, true, func(context.Context, []string, io.Writer, io.Writer, bool) int { t.Fatal("unexpected USB"); return 1 })
	if err != nil {
		t.Fatal(err)
	}
	server, err := ipc.Listen(context.Background(), root, s.handleIPC)
	if err != nil {
		t.Fatal(err)
	}
	defer server.Close()
	var out, stderr bytes.Buffer
	if code := runApp(context.Background(), []string{"refresh", "--config-dir", root}, &out, &stderr); code != 0 {
		t.Fatal(code, stderr.String())
	}
	var reply ipc.Response
	json.Unmarshal(out.Bytes(), &reply)
	var snapshot desktopSnapshot
	json.Unmarshal(reply.Data, &snapshot)
	if !snapshot.Demo || len(snapshot.States) != 2 {
		t.Fatal(out.String())
	}
	out.Reset()
	if code := runApp(context.Background(), []string{"read", "--alias", "unknown", "--config-dir", root}, &out, &stderr); code != 1 {
		t.Fatal(code)
	}
	if code := run(context.Background(), []string{"apply", "--profile", "anything"}, &out, &stderr); code != 5 {
		t.Fatal(code)
	}
	if err = s.SetAuto(false); err != nil {
		t.Fatal(err)
	}
	if err = s.SetCloseToTray(true); err != nil {
		t.Fatal(err)
	}
	again, err := newDesktopService(context.Background(), filepath.Dir(s.store.Path()), true, s.diagnostic)
	if err != nil || again.auto || !again.closeToTray {
		t.Fatal("settings not persistent", err)
	}
}
