package store

import (
	"context"
	"math"
	"slices"
	"strings"
	"unicode"
)

// The keyword rung for a query of several words, without embeddings. The caller
// (an agent) writes a question plus the identifiers it expects; ranking counts
// how many of those words one element holds, and a guessed name that does not
// exist still searches. Measured on the tuning half of an
// earlier question set (git history); stemming,
// column weights, a split-name column, a definitions-only second query and
// whole-file scoring did not help there and are not here.

// rankPool is how many matches are re-ranked, whatever the caller's limit.
const rankPool = 60

// functionWords are dropped from a query with nameStopWords: they rank nothing
// and dilute the word count. Separate because nameStopWords serves the name arm,
// which already refuses words this short.
var functionWords = map[string]bool{
	"a": true, "an": true, "is": true, "it": true, "of": true, "to": true,
	"in": true, "on": true, "or": true, "be": true, "by": true, "as": true,
	"at": true, "if": true, "no": true, "do": true, "so": true, "we": true,
}

// keywordTerm is one word of a query: the FTS5 term as ftsTerms wrote it and the
// word itself.
type keywordTerm struct{ expr, word string }

// keywordTerms is ftsTerms without repeats and function words (kept when the
// query has nothing else).
func keywordTerms(query string) []keywordTerm {
	var all, out []keywordTerm
	seen := map[string]bool{}
	for _, expr := range ftsTerms(query) {
		word := strings.Trim(expr, `"*`)
		low := strings.ToLower(word)
		if seen[low] {
			continue
		}
		seen[low] = true
		all = append(all, keywordTerm{expr, word})
		if !functionWord(low) {
			out = append(out, keywordTerm{expr, word})
		}
	}
	if len(out) == 0 {
		return all
	}
	return out
}

// HeldWords says which of query's words a text holds, one bit each: the words
// the keyword rung searches, matched as whole FTS5 tokens (a starred one as a
// prefix), with identifiers also read as the words they spell.
func HeldWords(query string) func(text string) uint64 {
	tokens := func(s string) []string {
		return strings.FieldsFunc(s, func(r rune) bool { return !unicode.IsLetter(r) && !unicode.IsNumber(r) })
	}
	phrase := func(words []string) string { return " " + strings.ToLower(strings.Join(words, " ")) + " " }
	var want [][]string
	for _, t := range keywordTerms(query) {
		forms := []string{phrase(tokens(t.word))}
		if split := SplitIdentifier(t.word); split != "" {
			forms = append(forms, " "+split+" ")
		}
		if strings.HasSuffix(t.expr, "*") {
			for i := range forms {
				forms[i] = strings.TrimSuffix(forms[i], " ")
			}
		}
		want = append(want, forms)
	}
	return func(text string) (held uint64) {
		raw := tokens(text)
		spelled := slices.Clone(raw)
		for i, w := range spelled {
			if split := SplitIdentifier(w); split != "" {
				spelled[i] = split
			}
		}
		whole, split := phrase(raw), phrase(spelled)
		for i, forms := range want[:min(len(want), 64)] {
			if slices.ContainsFunc(forms, func(f string) bool { return strings.Contains(whole, f) || strings.Contains(split, f) }) {
				held |= 1 << i
			}
		}
		return held
	}
}

func functionWord(low string) bool { return functionWords[low] || nameStopWords[low] }

// rankFuzzy is FindFuzzy for a query of two or more words. A guessed identifier
// also matches its split words, and one no element holds matches the nearest
// existing name and its longest word. The score is bm25 times the share of the
// query's word weight the element holds, so two different words beat one word
// repeated.
func (s *Store) rankFuzzy(ctx context.Context, query string, limit int) ([]FuzzyMatch, Arm, error) {
	terms := keywordTerms(query)
	var all []string
	holders := make([]map[string]bool, len(terms))
	for i, t := range terms {
		rows, err := s.holders(ctx, t.expr)
		if err != nil {
			return nil, ArmFTS5, err
		}
		exprs := []string{t.expr}
		if split := SplitIdentifier(t.word); split != "" {
			exprs = append(exprs, `"`+split+`"`)
			if len(rows) == 0 {
				name, err := s.similarName(ctx, split)
				if err != nil {
					return nil, ArmFTS5, err
				}
				if name != "" {
					exprs = append(exprs, `"`+name+`"`)
				}
				if part := longestWord(split); part != "" {
					exprs = append(exprs, `"`+part+`"`)
				}
			}
			if rows, err = s.holders(ctx, strings.Join(exprs, " OR ")); err != nil {
				return nil, ArmFTS5, err
			}
		}
		holders[i] = rows
		all = append(all, exprs...)
	}
	if len(all) == 0 {
		return nil, ArmFTS5, nil
	}
	if limit <= 0 {
		limit = 50
	}
	matches, err := s.matchElements(ctx, strings.Join(all, " OR "), max(limit, rankPool), ElementFilter{})
	if err != nil || len(terms) < 2 {
		return s.filled(ctx, matches, limit, err)
	}
	n, err := s.ElementCount(ctx)
	if err != nil {
		return nil, ArmFTS5, err
	}
	weights := make([]float64, len(terms))
	total := 0.0
	for i, rows := range holders {
		if c := float64(len(rows)); c > 0 {
			weights[i] = math.Log(1 + (float64(n)-c+0.5)/(c+0.5))
			total += weights[i]
		}
	}
	for i := range matches {
		held := 0.0
		for j, rows := range holders {
			if rows[matches[i].Element.QualifiedName] {
				held += weights[j]
			}
		}
		if total > 0 {
			matches[i].Score *= held / total
		}
	}
	// bm25 is negative: the best score is the smallest.
	slices.SortStableFunc(matches, func(a, b FuzzyMatch) int {
		switch {
		case a.Score < b.Score:
			return -1
		case a.Score > b.Score:
			return 1
		}
		return 0
	})
	return s.filled(ctx, matches, limit, nil)
}

// filled is the first limit matches of rankFuzzy, their text read.
func (s *Store) filled(ctx context.Context, matches []FuzzyMatch, limit int, err error) ([]FuzzyMatch, Arm, error) {
	matches = matches[:min(limit, len(matches))]
	if err == nil {
		err = s.fillMatches(ctx, matches)
	}
	return matches, ArmFTS5, err
}

// holders is the qualified names of this project's elements matching expr.
func (s *Store) holders(ctx context.Context, expr string) (map[string]bool, error) {
	rows, err := s.db.QueryContext(ctx, `SELECT ce.qualified_name FROM elements_fts
		JOIN code_elements ce ON ce.id = elements_fts.rowid
		WHERE elements_fts MATCH ? AND ce.project_id = ?`, expr, s.project)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]bool{}
	for rows.Next() {
		var qn string
		if err := rows.Scan(&qn); err != nil {
			return nil, err
		}
		out[qn] = true
	}
	return out, rows.Err()
}

// longestWord is the most specific word of a split identifier, "" when every
// word is a function word or shorter than three letters.
func longestWord(split string) string {
	best := ""
	for _, w := range strings.Fields(split) {
		if len(w) > 2 && len(w) > len(best) && !functionWord(w) {
			best = w
		}
	}
	return best
}

// similarName is the symbol name sharing the largest part of its words with the
// split identifier, at least two of them; the shorter name wins a tie. "" when
// no name does.
func (s *Store) similarName(ctx context.Context, split string) (string, error) {
	want := map[string]bool{}
	for _, w := range strings.Fields(split) {
		want[w] = true
	}
	var likes []string
	args := []any{s.project}
	for w := range want {
		if len(w) > 2 && !functionWord(w) {
			likes = append(likes, "name LIKE ?")
			args = append(args, "%"+w+"%")
		}
	}
	if len(likes) == 0 {
		return "", nil
	}
	rows, err := s.db.QueryContext(ctx, `SELECT DISTINCT name FROM code_elements
		WHERE project_id = ? AND element_type IN ('function','method','type','struct','interface','class','constant','variable')
		AND (`+strings.Join(likes, " OR ")+`)`, args...)
	if err != nil {
		return "", err
	}
	defer rows.Close()
	best, bestShare := "", 0.0
	for rows.Next() {
		var name string
		if err := rows.Scan(&name); err != nil {
			return "", err
		}
		shared, union := 0, len(want)
		seen := map[string]bool{}
		for _, w := range strings.Fields(SplitIdentifier(name)) {
			if seen[w] {
				continue
			}
			seen[w] = true
			if want[w] {
				shared++
			} else {
				union++
			}
		}
		share := float64(shared) / float64(union)
		if shared < 2 || share < bestShare {
			continue
		}
		if share == bestShare && (len(name) > len(best) || len(name) == len(best) && name > best) {
			continue
		}
		best, bestShare = name, share
	}
	return best, rows.Err()
}
