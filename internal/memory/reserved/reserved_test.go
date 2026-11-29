package reserved

import "testing"

func TestRedactBody(t *testing.T) {
	cases := []struct {
		name, body, want string
	}{
		{"empty body stays empty", "", ""},
		{"normal body is kept", `{"memories":[{"content":"plain note"}]}`, `{"memories":[{"content":"plain note"}]}`},
		{"reserved bank name redacted", `{"banks":["cci-p-0123456789abcdef"]}`, BodyRedaction},
		{"prefix matched case-insensitively", `{"banks":["CCI-P-0123456789abcdef"]}`, BodyRedaction},
		{"prefix inside a normal word is redacted (accepted over-redaction)", "the cci-ready dashboard", BodyRedaction},
		{"marker is not wrapped again", BodyRedaction, BodyRedaction},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if got := RedactBody(c.body); got != c.want {
				t.Fatalf("RedactBody(%q) = %q, want %q", c.body, got, c.want)
			}
		})
	}
}
