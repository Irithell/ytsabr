package sabr

import (
	"bufio"
	"bytes"
	"io"
	"testing"
)

// TestReadSize checks every encoded length of the UMP integer.
func TestReadSize(t *testing.T) {
	cases := map[string]int{
		"\x7f": 127, "\x80\x02": 128, "\xbf\xff": 16383, "\xc0\x00\x02": 16384,
		"\xe0\x00\x00\x02": 2097152, "\xf0\x01\x02\x03\x04": 0x04030201,
	}
	for encoded, want := range cases {
		got, err := readSize(bufio.NewReader(bytes.NewReader([]byte(encoded))))
		if err != nil || got != want {
			t.Errorf("readSize(%x) = %d, %v; want %d", encoded, got, err, want)
		}
	}
}

// TestReadPartTruncated checks that an incomplete part is not a normal end of stream.
func TestReadPartTruncated(t *testing.T) {
	for _, encoded := range []string{"\x15", "\x15\x03ab", "\x80"} {
		if _, _, err := readPart(bufio.NewReader(bytes.NewReader([]byte(encoded)))); err != io.ErrUnexpectedEOF {
			t.Errorf("readPart(%x) error = %v", encoded, err)
		}
	}
}

// TestDecode checks a round trip and malformed input.
func TestDecode(t *testing.T) {
	got, err := decode(message(nil).integer(1000, 1<<40).text(2, "abc"))
	if err != nil || got.integer(1000) != 1<<40 || string(got.bytes[2]) != "abc" {
		t.Fatalf("decode = %v, %v", got, err)
	}
	if _, err := decode([]byte{0x12, 0x05, 'a'}); err == nil {
		t.Fatal("decode accepted a truncated field")
	}
}
