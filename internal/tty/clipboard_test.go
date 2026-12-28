//go:build windows

package tty

import "testing"

func TestNormalizeClipboardPasteText(t *testing.T) {
	cases := []struct {
		name string
		in   string
		want string
	}{
		{
			name: "empty string",
			in:   "",
			want: "",
		},
		{
			name: "crlf normalized to lf",
			in:   "line1\r\nline2\r\nline3",
			want: "line1\nline2\nline3",
		},
		{
			name: "strips standard bracketed paste escapes",
			in:   "\x1b[200~hello world\x1b[201~",
			want: "hello world",
		},
		{
			name: "strips c1 csi bracketed paste escapes",
			in:   "\x9b200~echo ok\x9b201~",
			want: "echo ok",
		},
		{
			name: "strips nested bracketed paste escapes",
			in:   "\x1b[2\x1b[200~00~safe\x1b[201~\x1b[201~",
			want: "safe",
		},
		{
			name: "preserves unicode text",
			in:   "héllo 🌍\r\n日本語",
			want: "héllo 🌍\n日本語",
		},
	}

	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := NormalizeClipboardPasteText(tc.in); got != tc.want {
				t.Fatalf("NormalizeClipboardPasteText(%q) = %q, want %q", tc.in, got, tc.want)
			}
		})
	}
}
