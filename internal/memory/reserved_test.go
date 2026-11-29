package memory

import (
	"strings"
	"testing"
)

func TestReservedBank(t *testing.T) {
	reserved := []string{"cci-p-abc", "CCI-P-ABC", "Cci-archive"}
	for _, name := range reserved {
		if !ReservedBank(name) {
			t.Errorf("ReservedBank(%q) = false, want true", name)
		}
	}
	notReserved := []string{
		"cc-global",
		"ccarchive",
		"leankg-shared",
		"cc-p-abc",
		"",
		"x-cci-p-abc",
	}
	for _, name := range notReserved {
		if ReservedBank(name) {
			t.Errorf("ReservedBank(%q) = true, want false", name)
		}
	}
	// sanitizeBank rewrites the slash to an underscore, so this input is not a
	// reserved name even though its prefix before the rewrite looks like one.
	if got := ReservedBank("cci/p-abc"); got {
		t.Errorf("ReservedBank(%q) = true, want false (sanitized to cci_p-abc)", "cci/p-abc")
	}
	// URL-escaped input is rewritten by sanitizeBank: %2F becomes "_2F", so
	// "cci%2Fp-abc" is also not reserved.
	if got := ReservedBank("cci%2Fp-abc"); got {
		t.Errorf("ReservedBank(%q) = true, want false", "cci%2Fp-abc")
	}
}

// BankName must never derive a reserved name from a directory, whatever the
// case of its basename, so isolated project banks stay out of the cci- namespace.
func TestBankNameNeverReserved(t *testing.T) {
	dirs := []string{
		"/synthetic/cci-project",
		"/synthetic/CCI-Project",
		"/synthetic/cci-p-0123456789abcdef",
		"/synthetic/cci-archive",
	}
	seen := map[string]string{}
	for _, dir := range dirs {
		name := BankName(dir)
		if ReservedBank(name) {
			t.Errorf("BankName(%q) = %q is reserved, want not reserved", dir, name)
		}
		if again := BankName(dir); again != name {
			t.Errorf("BankName(%q) not deterministic: %q vs %q", dir, name, again)
		}
		if prev, ok := seen[name]; ok {
			t.Errorf("BankName(%q) = %q collides with %q", dir, name, prev)
		}
		seen[name] = dir
		if len(name) > 64 {
			t.Errorf("BankName(%q) = %q exceeds 64 chars", dir, name)
		}
	}
	long := "/synthetic/cci-" + strings.Repeat("a", 80)
	if name := BankName(long); ReservedBank(name) || len(name) > 64 {
		t.Errorf("BankName(long reserved) = %q (len %d), want not reserved and <= 64", name, len(name))
	}
}

// Ordinary directory names keep the exact bank names the code produced before
// the reserved-prefix guard.
func TestBankNameOrdinaryUnchanged(t *testing.T) {
	cases := map[string]string{
		"/synthetic/my-project": "my-project-24dpvt78i6swy",
		"/synthetic/cc-global":  "cc-global-1tb3fleeygtct",
	}
	for dir, want := range cases {
		if got := BankName(dir); got != want {
			t.Errorf("BankName(%q) = %q, want %q", dir, got, want)
		}
	}
}
