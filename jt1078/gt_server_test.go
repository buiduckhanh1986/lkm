package jt1078

import (
	"bytes"
	"errors"
	"io"
	"net"
	"testing"
	"time"

	"github.com/lkmio/lkm/log"
	"github.com/lkmio/lkm/stream"
	"github.com/lkmio/transport"
	"go.uber.org/zap"
)

// Simulate short writes and record deadlines without opening a TCP listener.
type echoConn struct {
	net.Conn
	sent     bytes.Buffer
	limit    int
	failure  error
	deadline time.Time
}

func (c *echoConn) SetWriteDeadline(deadline time.Time) error {
	c.deadline = deadline
	return nil
}

func (c *echoConn) Write(data []byte) (int, error) {
	if c.failure != nil {
		return 0, c.failure
	}
	if !c.deadline.After(time.Now()) {
		return 0, errors.New("missing write deadline")
	}
	if len(data) > c.limit {
		data = data[:c.limit]
	}
	return c.sent.Write(data)
}

func goTrackTestConn(t *testing.T) *echoConn {
	t.Helper()
	if log.Sugar == nil {
		log.Sugar = zap.NewNop().Sugar()
	}
	a, b := net.Pipe()
	t.Cleanup(func() { a.Close(); b.Close() })
	return &echoConn{Conn: a, limit: 3}
}

func setTestProbeTimeout(t *testing.T) {
	old := stream.AppConfig.ProbeTimeout
	stream.AppConfig.ProbeTimeout = 60000
	t.Cleanup(func() { stream.AppConfig.ProbeTimeout = old })
}

func TestGoTrackHeartbeatAndMedia(t *testing.T) {
	c := goTrackTestConn(t)
	setTestProbeTimeout(t)
	srv := NewGoTrackServer().(*goTrackServer)
	conn := transport.NewConn(c)
	srv.OnConnected(conn)
	t.Cleanup(func() { srv.OnDisConnected(conn, io.EOF) })
	s := conn.Data.(*goTrackSession)
	h := syntheticPacket(goTrackHeartbeat, 0, 11, nil)
	srv.OnPacket(conn, h[:17])
	if c.sent.Len() != 0 {
		t.Fatal("premature echo")
	}
	srv.OnPacket(conn, h[17:])
	if !bytes.Equal(c.sent.Bytes(), h) || !c.deadline.IsZero() {
		t.Fatal("expected immediate complete echo")
	}

	srv.OnPacket(conn, bytes.Repeat(h, 3))
	if s.media != nil || !bytes.Equal(c.sent.Bytes(), bytes.Repeat(h, 4)) {
		t.Fatal("heartbeat-only connection changed media state or echo")
	}

	first := syntheticPacket(VideoIFrameMark, PTVideoH264, 10, []byte("first"))
	first[15] |= 1
	last := syntheticPacket(VideoIFrameMark, PTVideoH264, 12, []byte("last"))
	last[15] |= 2
	srv.OnPacket(conn, first)
	if s.media == nil || s.media.GetID() != "123456789012/7" {
		t.Fatal("missing SIM/channel media source")
	}
	d := s.media.TransDemuxer.(*Demuxer)
	prev := d.prevPacket
	srv.OnPacket(conn, h)
	if d.prevPacket != prev || prev.seq != 10 || prev.ts != 12345 || len(s.media.OriginTracks()) != 0 {
		t.Fatal("heartbeat changed demuxer state")
	}
	srv.OnPacket(conn, append(bytes.Clone(h), last...))
	assembled, err := d.DataPipeline.Fetch(d.FindBufferIndex(PTVideoH264))
	if err != nil || string(assembled) != "firstlast" || d.prevPacket.seq != 12 || !bytes.Equal(c.sent.Bytes(), bytes.Repeat(h, 6)) {
		t.Fatalf("wrong assembly or echo, err=%v", err)
	}
}

func TestGoTrackWriteFailure(t *testing.T) {
	for _, fail := range []error{nil, io.ErrClosedPipe} {
		c := goTrackTestConn(t)
		c.limit, c.failure = 0, fail
		conn := transport.NewConn(c)
		srv := NewGoTrackServer().(*goTrackServer)
		srv.OnConnected(conn)
		srv.OnPacket(conn, syntheticPacket(goTrackHeartbeat, 0, 1, nil))
		if !conn.Data.(*goTrackSession).failed {
			t.Fatal("expected connection failure")
		}
		_ = conn.SetReadDeadline(time.Now().Add(time.Second))
		if _, err := conn.Read(make([]byte, 1)); !errors.Is(err, io.ErrClosedPipe) {
			t.Fatalf("expected closed socket, got %v", err)
		}
		srv.OnDisConnected(conn, io.EOF)
	}
}

func TestGoTrackStandardSessionUsesDelimiter(t *testing.T) {
	c := goTrackTestConn(t)
	setTestProbeTimeout(t)
	h := syntheticPacket(goTrackHeartbeat, 0, 1, nil)
	for _, version := range []int{2016, 2019} {
		server := NewServer(version).(*jtServer)
		s := server.OnNewSession(c)
		if s.decoder == nil || s.TransDemuxer.(*Demuxer).version != version {
			t.Fatal("unexpected standard session")
		}
		if _, err := s.Input(h); err != nil {
			t.Fatalf("delimiter emitted early: %v", err)
		}
		if c.sent.Len() != 0 {
			t.Fatal("standard session echoed heartbeat")
		}
		if _, err := s.Input(h[:4]); err == nil {
			t.Fatal("expected standard parser to reject heartbeat at next delimiter")
		}
		server.OnCloseSession(s)
	}
}
