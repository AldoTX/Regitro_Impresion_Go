package identity

import "testing"

func TestFormatMAC(t *testing.T) {
	cases := []struct {
		in   []byte
		want string
	}{
		{[]byte{0xAA, 0xBB, 0xCC, 0xDD, 0xEE, 0xFF}, "AA:BB:CC:DD:EE:FF"},
		{[]byte{0x00, 0x11, 0x22}, "00:11:22"},
		{[]byte{0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF, 0xFF}, "FF:FF:FF:FF:FF:FF:FF:FF"},
		{nil, ""},
		{[]byte{}, ""},
	}
	for _, tc := range cases {
		got := formatMAC(tc.in)
		if got != tc.want {
			t.Errorf("formatMAC(%v) = %q; want %q", tc.in, got, tc.want)
		}
	}
}

func TestIsZeroMAC(t *testing.T) {
	if !isZeroMAC([]byte{0, 0, 0, 0, 0, 0}) {
		t.Error("isZeroMAC(000000) = false; want true")
	}
	if isZeroMAC([]byte{0, 0, 0, 0, 0, 1}) {
		t.Error("isZeroMAC(000001) = true; want false")
	}
	if !isZeroMAC(nil) {
		t.Error("isZeroMAC(nil) = false; want true (no bytes = zero)")
	}
	if !isZeroMAC([]byte{}) {
		t.Error("isZeroMAC(empty) = false; want true")
	}
}

func TestSafeGet(t *testing.T) {
	// Caso normal
	got := safeGet(func() (string, error) { return "x", nil })
	if got != "x" {
		t.Errorf("safeGet(ok) = %q; want x", got)
	}
	// Caso error
	got = safeGet(func() (string, error) { return "", errTest })
	if got != "" {
		t.Errorf("safeGet(err) = %q; want vacio", got)
	}
}

type stringError string

func (e stringError) Error() string { return string(e) }

var errTest = stringError("fallo intencional")
