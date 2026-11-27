package ipc

import (
	"context"
	"encoding/json"
	winio "github.com/Microsoft/go-winio"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

func TestPipeRealTransportConcurrentClientsAndClose(t *testing.T) {
	root := t.TempDir()
	s, err := Listen(context.Background(), root, func(ctx context.Context, r Request) Response { return Response{Data: json.RawMessage(`{"ok":true}`)} })
	if err != nil {
		t.Fatal(err)
	}
	if duplicate, e := Listen(context.Background(), root, func(context.Context, Request) Response { return Response{} }); e == nil {
		duplicate.Close()
		t.Fatal("duplicate pipe accepted")
	}
	var wg sync.WaitGroup
	for range 4 {
		wg.Add(1)
		go func() {
			defer wg.Done()
			ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
			defer cancel()
			reply, e := Call(ctx, root, Request{Version: 1, Command: "status"})
			if e != nil || reply.PID != os.Getpid() || string(reply.Data) != `{"ok":true}` {
				t.Errorf("reply %+v %v", reply, e)
			}
		}()
	}
	wg.Wait()
	path, acl, _ := endpoint(root)
	sid, _ := userSID()
	if acl != "D:P(A;;GA;;;"+sid+")" || strings.Contains(acl, ";;;WD") {
		t.Fatal("unexpected ACL", acl)
	}
	ctx, cancel := context.WithTimeout(context.Background(), time.Second)
	defer cancel()
	idle, err := winio.DialPipeContext(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	defer idle.Close()
	done := make(chan struct{})
	go func() { s.Close(); close(done) }()
	select {
	case <-done:
	case <-time.After(time.Second):
		t.Fatal("close blocked on idle client")
	}
	ctx2, cancel2 := context.WithTimeout(context.Background(), 100*time.Millisecond)
	defer cancel2()
	if _, err = Call(ctx2, root, Request{Version: 1, Command: "status"}); err == nil {
		t.Fatal("absent server accepted")
	}
}
