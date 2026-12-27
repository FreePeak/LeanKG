package memory

import (
	"strings"

	"golang.org/x/text/unicode/norm"
)

// dStroke folds the Vietnamese đ, which has no Unicode decomposition, so the
// tokenizer's remove_diacritics leaves it alone.
var dStroke = strings.NewReplacer("đ", "d", "Đ", "D")

// searchFold is the form text is indexed and queried in: NFC, with đ folded to
// d. NFC matters on both sides, because a combining mark is neither a letter
// nor a digit and would split a decomposed word. The stored text is untouched.
func searchFold(s string) string { return dStroke.Replace(norm.NFC.String(s)) }
