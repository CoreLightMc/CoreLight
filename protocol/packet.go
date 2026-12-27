package protocol

import (
	"fmt"
	"runtime"
	"strings"
)

// Packet is one packet of the game. Protocol numbers decide how it is written: the same packet can be sent to any
// version between ACCEPTED_PROTOCOL's first and CURRENT_PROTOCOL.
type Packet interface {
	PID() int64
	PacketName() string
	DecodePayload(in *Reader, protocolId int64)
	EncodePayload(out *Writer, protocolId int64)
	header() *Header
}

// Header holds the split screen players a packet is from and for.
type Header struct{ SenderSubId, RecipientSubId int64 }

func (h *Header) header() *Header { return h }

// CanBeSentBeforeLogin tells whether a packet may be sent to a player who has not logged in. Few packets change it.
func (h *Header) CanBeSentBeforeLogin() bool { return false }

type packetInfo struct {
	new         func() Packet
	serverbound bool
}

func catch(name string, err *error) {
	switch x := recover().(type) {
	case nil:
	case *DecodeError:
		*err = fmt.Errorf("%s: %w", name, x)
	case runtime.Error: // a value is missing or an index in the packet is wrong
		*err = fmt.Errorf("%s: %w", name, x)
	default:
		panic(x)
	}
}

// Encode writes a packet with its header after b.
func Encode(out *Writer, pk Packet, protocolId int64) (err error) {
	defer catch(pk.PacketName(), &err)
	h := pk.header()
	out.VarIntWriteUnsignedInt(pk.PID() | h.SenderSubId<<10 | h.RecipientSubId<<12)
	pk.EncodePayload(out, protocolId)
	return nil
}

// Decode reads a packet with its header. A packet with an unknown ID gives a nil packet and no error.
func Decode(data []byte, protocolId int64, serverboundOnly bool) (pk Packet, err error) {
	name := "packet header"
	defer catch(name, &err)
	in := NewReader(data)
	head := in.VarIntReadUnsignedInt()
	info, ok := packets[head&0x3ff]
	if !ok || serverboundOnly && !info.serverbound {
		return nil, nil
	}
	p := info.new()
	h := p.header()
	h.SenderSubId, h.RecipientSubId = head>>10&3, head>>12&3
	if err := decodePayload(p, in, protocolId); err != nil {
		return nil, err
	}
	if n := in.GetUnreadLength(); n > 0 {
		return p, &UnreadError{p.PacketName(), n}
	}
	return p, nil
}

// UnreadError tells that a packet was read, but had more bytes than expected.
type UnreadError struct {
	Packet string
	Bytes  int64
}

func (e *UnreadError) Error() string {
	return fmt.Sprintf("%s: %d bytes were not read", e.Packet, e.Bytes)
}

func decodePayload(p Packet, in *Reader, protocolId int64) (err error) {
	defer catch(p.PacketName(), &err)
	p.DecodePayload(in, protocolId)
	return nil
}

// Supported tells whether players with a protocol number can join.
func Supported(protocolId int64) bool {
	for _, x := range ACCEPTED_PROTOCOL {
		if x == protocolId {
			return true
		}
	}
	return protocolId == CURRENT_PROTOCOL
}

// NameOf returns the name of a packet ID without "Packet", for logs.
func NameOf(id int64) string {
	if i, ok := packets[id]; ok {
		return strings.TrimSuffix(i.new().PacketName(), "Packet")
	}
	return fmt.Sprintf("unknown packet %#x", id)
}
