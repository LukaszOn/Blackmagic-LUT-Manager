package ipc

import (
	"context"
	"crypto/sha256"
	"errors"
	"fmt"
	winio "github.com/Microsoft/go-winio"
	"golang.org/x/sys/windows"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"
)

type Handler func(context.Context, Request) Response
type Server struct {
	listener net.Listener
	cancel   context.CancelFunc
	done     chan struct{}
	wg       sync.WaitGroup
}

func userSID() (string, error) {
	u, e := windows.GetCurrentProcessToken().GetTokenUser()
	if e != nil {
		return "", e
	}
	return u.User.Sid.String(), nil
}
func endpoint(root string) (string, string, error) {
	sid, err := userSID()
	if err != nil {
		return "", "", err
	}
	p, err := filepath.Abs(root)
	if err != nil {
		return "", "", err
	}
	hash := sha256.Sum256([]byte(sid + "|" + strings.ToLower(filepath.Clean(p))))
	return fmt.Sprintf(`\\.\pipe\LUTManager-%x`, hash[:20]), "D:P(A;;GA;;;" + sid + ")", nil
}

// Check both endpoints' process token, in addition to the pipe DACL. This rejects
// a pipe with our predictable name pre-created by a different Windows account.
func sameUser(c net.Conn, server bool) error {
	f, ok := c.(interface{ Fd() uintptr })
	if !ok {
		return errors.New("pipe handle unavailable")
	}
	var pid uint32
	var err error
	if server {
		err = windows.GetNamedPipeServerProcessId(windows.Handle(f.Fd()), &pid)
	} else {
		err = windows.GetNamedPipeClientProcessId(windows.Handle(f.Fd()), &pid)
	}
	if err != nil {
		return err
	}
	p, err := windows.OpenProcess(windows.PROCESS_QUERY_LIMITED_INFORMATION, false, pid)
	if err != nil {
		return err
	}
	defer windows.CloseHandle(p)
	var token windows.Token
	if err = windows.OpenProcessToken(p, windows.TOKEN_QUERY, &token); err != nil {
		return err
	}
	defer token.Close()
	u, err := token.GetTokenUser()
	if err != nil {
		return err
	}
	sid, err := userSID()
	if err != nil {
		return err
	}
	if u.User.Sid.String() != sid {
		return errors.New("IPC peer belongs to another Windows user")
	}
	return nil
}
func Listen(ctx context.Context, root string, handler Handler) (*Server, error) {
	path, acl, err := endpoint(root)
	if err != nil {
		return nil, err
	}
	// go-winio uses FILE_CREATE for its first handle and rejects remote clients.
	l, err := winio.ListenPipe(path, &winio.PipeConfig{SecurityDescriptor: acl, InputBufferSize: 4096, OutputBufferSize: 4096})
	if err != nil {
		return nil, err
	}
	ctx, cancel := context.WithCancel(ctx)
	s := &Server{listener: l, cancel: cancel, done: make(chan struct{})}
	go func() {
		select {
		case <-ctx.Done():
			l.Close()
		case <-s.done:
		}
	}()
	go func() {
		defer close(s.done)
		slots := make(chan struct{}, 8)
		for {
			c, e := l.Accept()
			if e != nil {
				return
			}
			select {
			case slots <- struct{}{}:
			default:
				c.Close()
				continue
			}
			s.wg.Add(1)
			go func() {
				var e error
				defer s.wg.Done()
				defer func() { <-slots }()
				defer c.Close()
				stop := context.AfterFunc(ctx, func() { c.Close() })
				defer stop()
				c.SetDeadline(time.Now().Add(3 * time.Second))
				if sameUser(c, false) != nil {
					return
				}
				var r Request
				if readFrame(c, &r, 4096) != nil {
					return
				}
				reply := Response{Version: 1, PID: os.Getpid()}
				if e = r.Validate(); e != nil {
					reply.Code = 2
					reply.Error = e.Error()
				} else {
					call, done := context.WithTimeout(ctx, 45*time.Second)
					defer done()
					c.SetDeadline(time.Now().Add(46 * time.Second))
					reply = handler(call, r)
					reply.Version = 1
					reply.PID = os.Getpid()
				}
				if e = writeFrame(c, reply, MaxResponse); e != nil {
					return
				}
			}()
		}
	}()
	return s, nil
}
func (s *Server) Close() { s.cancel(); s.listener.Close(); <-s.done; s.wg.Wait() }
func Call(ctx context.Context, root string, r Request) (Response, error) {
	var out Response
	if err := r.Validate(); err != nil {
		return out, err
	}
	path, _, err := endpoint(root)
	if err != nil {
		return out, err
	}
	c, err := winio.DialPipeContext(ctx, path)
	if err != nil {
		return out, fmt.Errorf("the app is not running or local IPC is unavailable: %w", err)
	}
	defer c.Close()
	stop := context.AfterFunc(ctx, func() { c.Close() })
	defer stop()
	if d, ok := ctx.Deadline(); ok {
		c.SetDeadline(d)
	}
	if err = sameUser(c, true); err != nil {
		return out, err
	}
	if err = writeFrame(c, r, 4096); err != nil {
		return out, err
	}
	if err = readFrame(c, &out, MaxResponse); err != nil {
		return out, err
	}
	if out.Version != 1 || out.Code < 0 || out.Code > 5 {
		return out, errors.New("invalid IPC response")
	}
	return out, nil
}
