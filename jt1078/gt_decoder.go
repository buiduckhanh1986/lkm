package jt1078

import (
	"encoding/binary"
	"fmt"
	"io"
)

const goTrackHeartbeat = 8

// A decoder belongs to one TCP reader. It buffers at most a 30-byte header
// and one packet (30 + 65535 bytes). Any error terminates the connection.
type goTrackDecoder struct {
	header     [30]byte
	used       int
	headerSize int
	packet     []byte
}

func goTrackHeaderSize(h []byte) (int, error) {
	if string(h[:4]) != "01cd" || h[4] != 0x81 {
		return 0, fmt.Errorf("invalid SOF or RTP header")
	}
	for _, b := range h[8:14] {
		if b>>4 > 9 || b&15 > 9 {
			return 0, fmt.Errorf("invalid BCD SIM")
		}
	}
	kind, fragment, pt := h[15]>>4, h[15]&15, h[5]&127
	switch {
	case h[15] == 0x80 && h[5] == 0x80:
		return 18, nil
	case kind <= VideoBFrameMark && fragment <= 3 && (pt == PTVideoH264 || pt == PTVideoH265):
		return 30, nil
	case kind == AudioFrameMark && fragment <= 3 && pt == PTAudioAAC:
		return 26, nil
	default:
		return 0, fmt.Errorf("invalid header: type %d, fragment %d, marker/PT %#x", kind, fragment, h[5])
	}
}

func (d *goTrackDecoder) input(data []byte, handle func([]byte) error) error {
	for len(data) > 0 {
		if d.packet == nil {
			if d.headerSize == 0 {
				n := copy(d.header[d.used:16], data)
				d.used += n
				data = data[n:]
				if d.used < 16 {
					return nil
				}
				size, err := goTrackHeaderSize(d.header[:16])
				if err != nil {
					return err
				}
				d.headerSize = size
			}
			n := copy(d.header[d.used:d.headerSize], data)
			d.used += n
			data = data[n:]
			if d.used < d.headerSize {
				return nil
			}
			length := int(binary.BigEndian.Uint16(d.header[d.used-2 : d.used]))
			if (d.header[15]>>4 == goTrackHeartbeat) != (length == 0) {
				return fmt.Errorf("invalid payload length %d for type %d", length, d.header[15]>>4)
			}
			// Packet.Unmarshal retains the payload in prevPacket. Give each
			// completed packet independent storage, including across reads.
			d.packet = make([]byte, d.used, d.used+length)
			copy(d.packet, d.header[:d.used])
		}

		n := copy(d.packet[len(d.packet):cap(d.packet)], data)
		d.packet = d.packet[:len(d.packet)+n]
		data = data[n:]
		if len(d.packet) == cap(d.packet) {
			packet := d.packet
			*d = goTrackDecoder{}
			if err := handle(packet); err != nil {
				return err
			}
		}
	}
	return nil
}

func (d *goTrackDecoder) finish() error {
	if d.used != 0 {
		return io.ErrUnexpectedEOF
	}
	return nil
}
