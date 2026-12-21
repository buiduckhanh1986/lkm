package jt1078

import (
	"bytes"
	"encoding/binary"
	"errors"
	"io"
	"testing"
)

func syntheticPacket(kind, pt byte, seq uint16, body []byte) []byte {
	size := 30
	switch kind {
	case goTrackHeartbeat:
		size = 18
	case AudioFrameMark:
		size = 26
	}
	p := make([]byte, size+len(body))
	copy(p, "01cd")
	p[4], p[5] = 0x81, pt|0x80
	binary.BigEndian.PutUint16(p[6:], seq)
	copy(p[8:], []byte{0x12, 0x34, 0x56, 0x78, 0x90, 0x12})
	p[14], p[15] = 7, kind<<4
	if size > 18 {
		binary.BigEndian.PutUint64(p[16:], 12345)
	}
	binary.BigEndian.PutUint16(p[size-2:], uint16(len(body)))
	copy(p[size:], body)
	return p
}

func TestGoTrackFraming(t *testing.T) {
	packets := [][]byte{
		syntheticPacket(goTrackHeartbeat, 0, 3, nil),
		syntheticPacket(VideoIFrameMark, PTVideoH264, 4, bytes.Repeat([]byte("01cd"), 1050)),
		syntheticPacket(VideoBFrameMark, PTVideoH265, 5, bytes.Repeat([]byte{9}, 65535)),
		syntheticPacket(AudioFrameMark, PTAudioAAC, 6, []byte{1, 2, 3}),
	}
	all := bytes.Join(packets, nil)
	for _, chunk := range []int{1, 7, 25, 31, 4096, len(all)} {
		var d goTrackDecoder
		var got [][]byte
		for offset := 0; offset < len(all); {
			size := chunk
			if size > len(all)-offset {
				size = len(all) - offset
			}
			read := bytes.Clone(all[offset : offset+size])
			err := d.input(read, func(packet []byte) error {
				got = append(got, packet)
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			for i := range read {
				read[i] = 0
			}
			offset += size
		}
		if len(got) != len(packets) || d.finish() != nil {
			t.Fatalf("chunk %d: got %d packets", chunk, len(got))
		}
		for i, p := range packets {
			if !bytes.Equal(got[i], p) {
				t.Fatalf("chunk %d, packet %d differs", chunk, i)
			}
			if i > 0 {
				var parsed Packet
				start := 30
				if p[15]>>4 == AudioFrameMark {
					start = 26
				}
				if err := parsed.Unmarshal(got[i][4:]); err != nil || parsed.ts != 12345 || parsed.seq != uint16(3+i) || parsed.simNumber != "123456789012" || parsed.channelNumber != 7 || !bytes.Equal(parsed.payload, p[start:]) {
					t.Fatalf("packet %d: unexpected JT1078 parse", i)
				}
			}
		}
	}
}

func TestGoTrackInvalidAndTruncated(t *testing.T) {
	heartbeat := syntheticPacket(goTrackHeartbeat, 0, 1, nil)
	video := syntheticPacket(VideoPFrameMark, PTVideoH264, 2, []byte{1})
	for _, tc := range []struct {
		packet []byte
		offset int
		value  byte
	}{
		{heartbeat, 0, 0}, {heartbeat, 4, 0}, {heartbeat, 5, 0}, {heartbeat, 5, 0x81}, {heartbeat, 15, 0x81}, {heartbeat, 16, 1}, {heartbeat, 17, 1},
		{video, 5, 19}, {video, 8, 0xaf}, {video, 15, 0xf0}, {video, 15, 4}, {video, 29, 0},
	} {
		p := bytes.Clone(tc.packet)
		p[tc.offset] = tc.value
		var d goTrackDecoder
		if err := d.input(p, func([]byte) error { t.Fatal("dispatched malformed packet"); return nil }); err == nil {
			t.Errorf("accepted mutation at %d", tc.offset)
		}
	}
	for _, p := range [][]byte{heartbeat, video} {
		for cut := 1; cut < len(p); cut++ {
			var d goTrackDecoder
			err := d.input(p[:cut], func([]byte) error { t.Fatal("dispatched partial packet"); return nil })
			if err != nil || !errors.Is(d.finish(), io.ErrUnexpectedEOF) {
				t.Fatalf("cut %d: %v", cut, err)
			}
		}
	}
}
