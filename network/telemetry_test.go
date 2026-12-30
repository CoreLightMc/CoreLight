package network

import "testing"

type measuredTransport struct{ nobody }

func (measuredTransport) ReadPacket() ([]byte, error) { return []byte{0, 1, 2}, nil }
func (measuredTransport) Write(b []byte) (int, error) { return len(b), nil }

func TestTransportCounters(t *testing.T) {
	var l Listener
	c := newConn(measuredTransport{}, Compression{})
	c.bytes = &l.bytes
	if err := c.writeRaw([]byte{1, 2, 3}); err != nil {
		t.Fatal(err)
	}
	if _, err := c.readBatch(); err == nil {
		t.Fatal("expected invalid packet header")
	}
	if up, down := l.Bytes(); up != 4 || down != 3 {
		t.Fatal(up, down)
	}
}

func TestBoundAddress(t *testing.T) {
	for _, addr := range []string{"127.0.0.1:0", "[::1]:0"} {
		var l Listener
		c, err := (socketReporter{&l}).ListenPacket("udp", addr)
		if err != nil {
			if addr == "[::1]:0" {
				continue
			}
			t.Fatal(err)
		}
		v4, v6 := l.RakNetAddresses()
		c.Close()
		if addr == "127.0.0.1:0" && v4 == "" || addr == "[::1]:0" && v6 == "" || v4+v6 != c.LocalAddr().String() {
			t.Fatal(addr, v4, v6)
		}
	}
}
