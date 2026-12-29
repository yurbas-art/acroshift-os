package main

import (
	"bytes"
	"encoding/binary"
	"testing"
)

func TestReadPacket(t *testing.T) {
	const command uint32 = 0x45545257 // WRTE
	for _, tc := range []struct {
		name                    string
		length, checksum, magic uint32
		valid                   bool
	}{
		{"write", 3, 294, ^command, true},
		{"wrong magic", 3, 294, 0, false},
		{"bad checksum", 3, 0, ^command, false},
		{"short read", 4, 294, ^command, false},
		{"oversize", maxPayload + 1, 294, ^command, false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var wire bytes.Buffer
			words := [6]uint32{command, 1, 2, tc.length, tc.checksum, tc.magic}
			if err := binary.Write(&wire, binary.LittleEndian, words); err != nil {
				t.Fatal(err)
			}
			wire.WriteString("abc")
			h, p, err := readPacket(&wire)
			if (err == nil) != tc.valid {
				t.Fatalf("unexpected result: %v", err)
			}
			if tc.valid && (string(p) != "abc" || h.Arg0 != 1 || h.Arg1 != 2) {
				t.Fatal("packet changed")
			}
			if tc.length > maxPayload && wire.Len() != 3 {
				t.Fatal("consumed oversized payload")
			}
		})
	}
}
