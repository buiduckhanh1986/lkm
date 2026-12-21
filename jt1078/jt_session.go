package jt1078

import (
	"fmt"
	"github.com/lkmio/lkm/log"
	"github.com/lkmio/lkm/stream"
	"github.com/lkmio/transport"
	"net"
	"strconv"
	"time"
)

type Session struct {
	stream.PublishSource
	decoder       *transport.DelimiterFrameDecoder
	receiveBuffer []byte
}

func (s *Session) Input(data []byte) (int, error) {
	var n int
	for length := len(data); n < length; {
		i, bytes, err := s.decoder.Input(data[n:])
		if err != nil {
			return -1, err
		} else if len(bytes) < 1 {
			break
		}

		n += i
		if err := inputMedia(&s.PublishSource, s, bytes); err != nil {
			return -1, err
		}
	}

	return 0, nil
}

func inputMedia(publisher *stream.PublishSource, source stream.Source, packet []byte) error {
	demuxer := publisher.TransDemuxer.(*Demuxer)
	first := demuxer.prevPacket == nil
	if _, err := publisher.Input(packet); err != nil {
		return err
	}
	if first && demuxer.prevPacket != nil {
		source.SetID(demuxer.sim + "/" + strconv.Itoa(demuxer.channel))
		stream.PreparePublishSourceWithAsync(source, true)
	}
	return nil
}

func (s *Session) Close() {
	log.Sugar.Infof("1078推流结束 %s", s.String())

	s.PublishSource.Close()
}

func NewSession(conn net.Conn, version int) *Session {
	delimiter := [4]byte{0x30, 0x31, 0x63, 0x64}
	session := Session{
		decoder:       transport.NewDelimiterFrameDecoder(1024*1024*2, delimiter[:]),
		receiveBuffer: stream.TCPReceiveBufferPool.Get().([]byte),
	}
	initMediaSource(&session.PublishSource, &session, conn, version)
	return &session
}

func initMediaSource(publisher *stream.PublishSource, source stream.Source, conn net.Conn, version int) {
	publisher.Conn = conn
	publisher.Type = stream.SourceType1078
	publisher.SessionID = fmt.Sprintf("%d", time.Now().UnixMilli())
	publisher.TransDemuxer = NewDemuxer(version)
	publisher.TransDemuxer.SetHandler(publisher)
	publisher.TransDemuxer.SetOnPreprocessPacketHandler(publisher.OnPreprocessPacket)
	publisher.Init()
	stream.LoopEvent(source)
}
