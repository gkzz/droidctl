package adb

import (
	"context"
	"errors"
	"net"
)

var ErrTransportLost = errors.New("ADB transport lost")

// TransportSession remembers observed loss. A live tracker cannot prove
// continuity between discovery and dispatch, so it exposes no device services.
type TransportSession struct {
	server *ManagedServer
	id     uint64
	ctx    context.Context
	stop   context.CancelCauseFunc
	done   chan struct{}
}

// TrackTransport waits for a matching first snapshot. The caller must keep ctx
// alive for the session and call Close when finished.
func (s *ManagedServer) TrackTransport(ctx context.Context, selected Device) (*TransportSession, error) {
	if selected.Serial == "" || selected.Serial == MissingSerial || selected.State != "device" ||
		selected.TransportID == nil || *selected.TransportID == 0 {
		return nil, ErrTransportLost
	}
	ctx, stop := context.WithCancelCause(ctx)
	session := &TransportSession{server: s, id: *selected.TransportID, ctx: ctx, stop: stop, done: make(chan struct{})}
	ready := make(chan struct{})
	go func() {
		defer close(session.done)
		err := s.exchange(ctx, "host:track-devices-l", func(conn net.Conn) error {
			return session.track(conn, selected.Serial, ready)
		})
		stop(err)
	}()
	return session.awaitReady(ready)
}

func (s *TransportSession) track(conn net.Conn, serial string, ready chan<- struct{}) error {
	for first := true; ; first = false {
		if err := s.checkSnapshot(conn, serial); err != nil {
			s.stop(errors.Join(context.Cause(s.server.ctx), err))
			return err
		}
		if first {
			close(ready)
		}
	}
}

func (s *TransportSession) awaitReady(ready <-chan struct{}) (*TransportSession, error) {
	select {
	case <-ready:
		// Server exit can precede the cancellation callback in exchange.
		if cause := context.Cause(s.server.ctx); cause != nil {
			s.stop(cause)
		}
		if s.ctx.Err() == nil {
			return s, nil
		}
		<-s.done
	case <-s.done:
	}
	return nil, s.err()
}

func (s *TransportSession) checkSnapshot(conn net.Conn, serial string) error {
	rows, err := readADBString(conn)
	if err != nil {
		return err
	}
	devices, err := parseDevices("List of devices attached\n" + rows)
	if err != nil {
		return err
	}
	found := false
	for _, d := range devices {
		if d.Serial != serial {
			continue
		}
		if found || d.State != "device" || d.TransportID == nil || *d.TransportID != s.id {
			return ErrTransportLost
		}
		found = true
	}
	if !found {
		return ErrTransportLost
	}
	return nil
}

func (s *TransportSession) Done() <-chan struct{} { return s.done }
func (s *TransportSession) Close() {
	s.stop(context.Canceled)
	<-s.done
}

func (s *TransportSession) err() error {
	err := context.Cause(s.ctx)
	if err == nil || errors.Is(err, ErrTransportLost) {
		return err
	}
	return errors.Join(ErrTransportLost, err)
}

// CheckTransport only probes selection. A failed probe ends the session.
func (s *TransportSession) CheckTransport(ctx context.Context) error {
	if err := s.err(); err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	interrupt := context.AfterFunc(s.ctx, cancel)
	defer interrupt()
	if err := s.server.CheckTransport(ctx, &s.id); err != nil {
		s.stop(err)
	}
	return s.err()
}
