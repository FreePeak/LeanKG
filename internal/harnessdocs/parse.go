package harnessdocs

import (
	"fmt"
	"strings"
	"unicode"

	"gopkg.in/yaml.v3"

	"github.com/FreePeak/LeanKG/internal/ccmemory"
	"github.com/FreePeak/LeanKG/internal/mdmeta"
	"github.com/FreePeak/LeanKG/internal/memory"
)

// Field caps.
const (
	bodyCap    = 4 << 10 // bytes of the body kept for keyword search
	excerptCap = 300     // characters of an excerpt and of a description
	nameCap    = 120

	redactMargin = 1 << 10
)

// scopingKeys are the frontmatter keys that say when a file applies.
var scopingKeys = []string{"paths", "globs", "glob", "trigger"}

// parsed is what one file says about itself. Every field is redacted.
type parsed struct {
	name        string // frontmatter name; empty when it has none
	description string
	scoping     string // "key: value" lines of the path-scoping fields
	body        string
}

// parse reads the frontmatter and the body of one file. Frontmatter is YAML;
// where it is not valid (an unquoted *.ts) the line-based reader is used.
func parse(content []byte) parsed {
	text := strings.ReplaceAll(strings.TrimPrefix(string(content), "\ufeff"), "\r\n", "\n")
	meta, body := map[string]any{}, strings.Trim(text, "\n")
	if block, ok := frontmatter(text); ok {
		lines, rest := mdmeta.SplitFrontmatter(text)
		body = rest
		if yaml.Unmarshal([]byte(block), &meta) != nil {
			meta = map[string]any{}
			for k, v := range lines {
				meta[k] = strings.Trim(v, `"'`)
			}
		}
	}
	// Only the head is kept. It is redacted with a margin past the cap, so a
	// secret the cut would split is still masked whole.
	body = capBytes(memory.Redact(capBytes(body, bodyCap+redactMargin)), bodyCap)
	p := parsed{
		name:        clean(memory.Redact(scalar(meta["name"])), nameCap),
		description: clean(memory.Redact(scalar(meta["description"])), excerptCap),
		body:        body,
	}
	if p.description == "" {
		p.description = clean(strings.TrimLeft(firstLine(body), "# "), excerptCap)
	}
	var scoping []string
	for _, k := range scopingKeys {
		if v := scalar(meta[k]); v != "" {
			scoping = append(scoping, k+": "+clean(memory.Redact(v), excerptCap))
		}
	}
	p.scoping = strings.Join(scoping, "\n")
	return p
}

// frontmatter returns the text between the leading --- fences.
func frontmatter(text string) (string, bool) {
	rest, ok := strings.CutPrefix(strings.TrimLeft(text, "\n"), "---\n")
	if !ok {
		return "", false
	}
	block, _, ok := strings.Cut(rest, "\n---")
	return block, ok
}

// scalar renders a YAML value as one string; a list is joined.
func scalar(v any) string {
	switch x := v.(type) {
	case nil:
		return ""
	case string:
		return strings.TrimSpace(x)
	case []any:
		parts := make([]string, 0, len(x))
		for _, item := range x {
			parts = append(parts, scalar(item))
		}
		return strings.Join(parts, ", ")
	}
	return fmt.Sprint(v)
}

// clean makes s one line without control or format characters (bidi
// overrides, zero-width marks), cut to max characters.
func clean(s string, max int) string {
	s = strings.Map(func(r rune) rune {
		if unicode.Is(unicode.Cf, r) {
			return -1
		}
		return r
	}, strings.ToValidUTF8(s, ""))
	return ccmemory.OneLine(s, max)
}

func capBytes(s string, max int) string {
	if len(s) <= max {
		return s
	}
	return strings.ToValidUTF8(s[:max], "")
}

func firstLine(body string) string {
	for line := range strings.SplitSeq(body, "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}
