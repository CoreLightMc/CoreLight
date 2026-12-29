package protocol

import (
	"bytes"
	"errors"
	"math/rand"
	"slices"
	"testing"
)

// Random data in packets must give errors, never a crash or an endless loop.
func TestDecodeGarbage(t *testing.T) {
	r := rand.New(rand.NewSource(1))
	buf := make([]byte, 200)
	n, ok := 0, 0
	ids := make([]int64, 0, len(packets))
	for id := range packets {
		ids = append(ids, id)
	}
	slices.Sort(ids)
	for _, id := range ids {
		for _, v := range append([]int64{CURRENT_PROTOCOL}, ACCEPTED_PROTOCOL...) {
			r.Read(buf)
			for i := range buf { // mostly small numbers, to get past lengths and types
				if r.Intn(3) > 0 {
					buf[i] &= 3
				}
			}
			w := NewWriter()
			w.VarIntWriteUnsignedInt(id)
			pk, err := Decode(append(w.Bytes(), buf...), v, false)
			n++
			var unread *UnreadError
			if err != nil && !errors.As(err, &unread) {
				continue
			}
			ok++
			// What was read and written again must be read the same way.
			a, b := NewWriter(), NewWriter()
			var refused *DecodeError // a value the version does not have
			if err := Encode(a, pk, v); errors.As(err, &refused) {
				continue
			} else if err != nil {
				t.Errorf("protocol %d: %v", v, err)
				continue
			}
			pk2, err := Decode(a.Bytes(), v, false)
			if err != nil {
				t.Errorf("protocol %d: reading %s again: %v", v, pk.PacketName(), err)
				continue
			}
			if err := Encode(b, pk2, v); err != nil || !bytes.Equal(a.Bytes(), b.Bytes()) {
				t.Errorf("protocol %d: %s changed when read again (%v)", v, pk.PacketName(), err)
			}
		}
	}
	t.Logf("%d packets, %d of them valid", n, ok)
	if ok < n/20 {
		t.Error("too few valid packets for a useful test")
	}
}

// Protocol 766 uses only a boolean for enabled legacy aim assist. Later
// protocols retain the full configuration.
func TestCameraPresetAimAssistRoundTrip(t *testing.T) {
	presetID := "test:assist"
	for _, version := range []int64{PROTOCOL_1_21_40, PROTOCOL_1_21_50, PROTOCOL_1_21_60, CURRENT_PROTOCOL} {
		pk := CameraPresetsPacket_Create([]*CameraPreset{
			{Name: "test:active", AimAssist: &CameraPresetAimAssist{PresetId: &presetID}},
			{Name: "test:inactive"},
		})
		out := NewWriter()
		if err := Encode(out, pk, version); err != nil {
			t.Fatalf("protocol %d: encode: %v", version, err)
		}
		decoded, err := Decode(out.Bytes(), version, false)
		if err != nil {
			t.Fatalf("protocol %d: decode: %v", version, err)
		}
		presets := decoded.(*CameraPresetsPacket).Presets
		if len(presets) != 2 || presets[0].Name != "test:active" || presets[1].Name != "test:inactive" || presets[1].AimAssist != nil {
			t.Fatalf("protocol %d: camera presets changed: %+v", version, presets)
		}
		assist := presets[0].AimAssist
		switch {
		case version < PROTOCOL_1_21_50:
			if assist != nil {
				t.Fatalf("protocol %d: unexpected aim assist", version)
			}
		case version < PROTOCOL_1_21_60:
			if assist == nil || assist.PresetId != nil || assist.TargetMode != nil || assist.ViewAngle != nil || assist.Distance != nil {
				t.Fatalf("protocol %d: expected only legacy aim-assist flag", version)
			}
		default:
			if assist == nil || assist.PresetId == nil || *assist.PresetId != presetID {
				t.Fatalf("protocol %d: aim-assist configuration changed", version)
			}
		}
		again := NewWriter()
		if err := Encode(again, decoded, version); err != nil || !bytes.Equal(out.Bytes(), again.Bytes()) {
			t.Fatalf("protocol %d: round trip changed the encoded packet: %v", version, err)
		}
	}
}
