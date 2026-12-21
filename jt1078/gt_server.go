package jt1078

import (
	"encoding/binary"
	"fmt"
	"io"
	"net"
	"time"

	"github.com/lkmio/lkm/log"
	"github.com/lkmio/lkm/stream"
	"github.com/lkmio/transport"
)

// Each transport connection runs its callbacks serially on its own reader
// goroutine. That goroutine is the only writer to the GoTrack socket.
type goTrackSession struct {
	conn    net.Conn
	decoder goTrackDecoder
	media   *stream.PublishSource
	failed  bool
}

func (s *goTrackSession) handle(packet []byte) (err error) {
	if packet[15]>>4 == goTrackHeartbeat {
		if err := echoHeartbeat(s.conn, packet); err != nil {
			return fmt.Errorf("heartbeat write: %w", err)
		}
		log.Sugar.Debugf("GoTrack heartbeat echoed to %s, sequence %d", s.conn.RemoteAddr(), binary.BigEndian.Uint16(packet[6:8]))
		return nil
	}

	// Some shared codec parsers panic on malformed media. Limit failure to
	// this publisher, preserving standard JT1078's existing error handling.
	defer func() {
		if r := recover(); r != nil {
			err = fmt.Errorf("media processing panic (%T)", r)
		}
	}()
	if s.media == nil {
		s.media = &stream.PublishSource{}
		initMediaSource(s.media, s.media, s.conn, 2016)
	}
	if err := inputMedia(s.media, s.media, packet[4:]); err != nil {
		return fmt.Errorf("media processing: %w", err)
	}
	return nil
}

func echoHeartbeat(conn net.Conn, packet []byte) error {
	if err := conn.SetWriteDeadline(time.Now().Add(2 * time.Second)); err != nil {
		return err
	}
	for len(packet) > 0 {
		n, err := conn.Write(packet)
		if err != nil {
			return err
		}
		if n <= 0 || n > len(packet) {
			return io.ErrShortWrite
		}
		packet = packet[n:]
	}
	return conn.SetWriteDeadline(time.Time{})
}

type goTrackServer struct {
	tcp transport.TCPServer
	stream.StreamServer[*goTrackSession]
}

func NewGoTrackServer() Server {
	s := &goTrackServer{}
	s.SourceType = stream.SourceType1078
	s.Handler = s
	return s
}

func (s *goTrackServer) Start(addr net.Addr) error {
	// Keep port reuse disabled so a conflicting TCP bind fails at startup.
	if err := s.tcp.Bind(addr); err != nil {
		return err
	}
	s.tcp.SetHandler(s)
	s.tcp.Accept()
	return nil
}

func (s *goTrackServer) Close() { s.tcp.Close() }

func (s *goTrackServer) OnNewSession(conn net.Conn) *goTrackSession {
	log.Sugar.Infof("GoTrack camera connected from %s", conn.RemoteAddr())
	return &goTrackSession{conn: conn}
}

func (s *goTrackServer) OnPacket(conn net.Conn, data []byte) []byte {
	session := conn.(*transport.Conn).Data.(*goTrackSession)
	if err := session.decoder.input(data, session.handle); err != nil {
		log.Sugar.Warnf("GoTrack input error from %s: %v", conn.RemoteAddr(), err)
		session.failed = true
		_ = conn.Close()
	}
	return nil
}

func (s *goTrackServer) OnCloseSession(session *goTrackSession) {
	if err := session.decoder.finish(); err != nil && !session.failed {
		log.Sugar.Warnf("GoTrack truncated packet from %s: %v", session.conn.RemoteAddr(), err)
	}
	log.Sugar.Infof("GoTrack camera disconnected from %s", session.conn.RemoteAddr())
	if session.media != nil {
		session.media.Close()
	}
}
