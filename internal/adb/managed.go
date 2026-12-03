package adb

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"sync"
)

var ErrManagedServerLost = errors.New("managed ADB server lost")

// ManagedServer owns a private ADB listener and its single foreground process.
// Keep it open through device operations and cleanup, then call Close.
type ManagedServer struct {
	socket   string
	identity os.FileInfo
	ctx      context.Context
	close    func() error
}

// StartManagedServer starts ADB with an inherited listener. The listener stays
// reserved until Close, even if the server exits.
func StartManagedServer(ctx context.Context, config Config) (*ManagedServer, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if config.Host != nil || config.Port != nil {
		return nil, errors.New("managed ADB does not accept a server host or port")
	}
	path, err := executablePath(config.Path)
	if err != nil {
		return nil, err
	}

	dir, err := os.MkdirTemp("", "droidctl-adb-")
	if err != nil {
		return nil, err
	}
	socket := filepath.Join(dir, "adb.sock")
	listener, err := net.ListenUnix("unix", &net.UnixAddr{Name: socket, Net: "unix"})
	if err != nil {
		return nil, errors.Join(fmt.Errorf("listen for managed ADB: %w", err), os.Remove(dir))
	}
	defer func() {
		if err != nil {
			_ = listener.Close()
			_ = os.Remove(dir)
		}
	}()
	identity, err := os.Lstat(socket)
	if err != nil {
		return nil, err
	}
	listenerFile, err := listener.File()
	if err != nil {
		return nil, err
	}
	defer func() { _ = listenerFile.Close() }()

	// The owner closes the server after any bounded device cleanup.
	serverCtx, stop := context.WithCancelCause(context.WithoutCancel(ctx))
	cmd := exec.CommandContext(serverCtx, path, "-L", "acceptfd:3", "server", "nodaemon")
	cmd.Env = adbEnvironment()
	cmd.ExtraFiles = []*os.File{listenerFile}
	if err = ctx.Err(); err == nil {
		err = cmd.Start()
	}
	if err != nil {
		stop(err)
		return nil, fmt.Errorf("start managed ADB: %w", err)
	}
	done := make(chan struct{})
	go func() {
		waitErr := cmd.Wait()
		stop(errors.Join(ErrManagedServerLost, waitErr))
		close(done)
	}()

	listener.SetUnlinkOnClose(false)
	server := &ManagedServer{socket: socket, identity: identity, ctx: serverCtx}
	server.close = sync.OnceValue(func() error {
		stop(ErrManagedServerLost)
		<-done
		var unlinkErr error
		if server.originalSocket() {
			unlinkErr = os.Remove(socket)
		}
		return errors.Join(unlinkErr, listener.Close(), os.Remove(dir))
	})
	return server, nil
}

func (s *ManagedServer) Close() error { return s.close() }

func (s *ManagedServer) ListDevices(ctx context.Context) ([]Device, error) {
	var rows string
	err := s.exchange(ctx, "host:devices-l", func(conn net.Conn) error {
		var err error
		rows, err = readADBString(conn)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("list managed ADB devices: %w", err)
	}
	return parseDevices("List of devices attached\n" + rows)
}

// CheckTransport checks the transport ID from discovery on this server.
// Device requests must select the transport again on the connection they use.
func (s *ManagedServer) CheckTransport(ctx context.Context, id *uint64) error {
	if id == nil || *id == 0 {
		return errors.New("positive ADB transport ID required")
	}
	return s.exchange(ctx, "host:transport-id:"+strconv.FormatUint(*id, 10), func(net.Conn) error {
		return nil
	})
}

func (s *ManagedServer) exchange(ctx context.Context, request string, readResponse func(net.Conn) error) error {
	if err := context.Cause(s.ctx); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	if !s.originalSocket() {
		return ErrManagedServerLost
	}
	var dialer net.Dialer
	conn, err := dialer.DialContext(ctx, "unix", s.socket)
	if err != nil {
		return errors.Join(context.Cause(s.ctx), ctx.Err(), err)
	}
	defer func() { _ = conn.Close() }()
	interrupt := context.AfterFunc(ctx, func() { _ = conn.Close() })
	defer interrupt()
	if !s.originalSocket() {
		return ErrManagedServerLost
	}
	if err := errors.Join(context.Cause(s.ctx), ctx.Err()); err != nil {
		return err
	}
	if err := sendADBRequest(conn, request); err != nil {
		return errors.Join(context.Cause(s.ctx), ctx.Err(), err)
	}
	return errors.Join(readResponse(conn), context.Cause(s.ctx), ctx.Err())
}

func (s *ManagedServer) originalSocket() bool {
	current, err := os.Lstat(s.socket)
	return err == nil && os.SameFile(s.identity, current)
}

func sendADBRequest(conn net.Conn, request string) error {
	if _, err := fmt.Fprintf(conn, "%04x%s", len(request), request); err != nil {
		return err
	}
	var status [4]byte
	if _, err := io.ReadFull(conn, status[:]); err != nil {
		return err
	}
	switch string(status[:]) {
	case "OKAY":
		return nil
	case "FAIL":
		message, err := readADBString(conn)
		if err != nil {
			return err
		}
		return fmt.Errorf("ADB server rejected request: %s", message)
	default:
		return errors.New("invalid ADB response status")
	}
}

func readADBString(conn net.Conn) (string, error) {
	var prefix [4]byte
	if _, err := io.ReadFull(conn, prefix[:]); err != nil {
		return "", err
	}
	size, err := strconv.ParseUint(string(prefix[:]), 16, 16)
	if err != nil {
		return "", errors.New("invalid ADB response length")
	}
	data := make([]byte, int(size))
	_, err = io.ReadFull(conn, data)
	return string(data), err
}
