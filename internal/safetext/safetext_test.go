package safetext

import "testing"

func TestString(t *testing.T) {
	tests := []struct{ in, want string }{
		{"plain text", "plain text"},
		{"tab\tand\nnewline", "tab\tand\nnewline"},
		{"crlf\r\nkept", "crlf\r\nkept"},
		{"lone\rcr", "lone?cr"},
		{"\x1b]52;c;cm0gLXJm\x07", "?]52;c;cm0gLXJm?"}, // OSC 52 clipboard write
		{"\x1b[2Ahidden", "?[2Ahidden"},                // cursor up
		{"del\x7f", "del?"},
		{"c1 \u009b31m", "c1 ??31m"}, // 8-bit CSI, two bytes in UTF-8
		{"é ü 世界", "é ü 世界"},         // other multibyte text untouched
		{"ends in \xc2", "ends in \xc2"},
	}
	for _, tt := range tests {
		got := String(tt.in)
		if got != tt.want {
			t.Errorf("String(%q) = %q, want %q", tt.in, got, tt.want)
		}
		if len(got) != len(tt.in) {
			t.Errorf("String(%q) changed length %d -> %d", tt.in, len(tt.in), len(got))
		}
		if HasControl(tt.in) != (got != tt.in) {
			t.Errorf("HasControl(%q) = %v, disagrees with String", tt.in, HasControl(tt.in))
		}
	}
}
