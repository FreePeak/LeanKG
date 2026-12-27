package store

import (
	"context"
	"database/sql"
	"errors"
	"math"
	"slices"
	"strings"
)

// The keyword rung for a query of several words, without embeddings. The caller
// (an agent) writes a question plus the identifiers it expects; ranking counts
// how many of those words one element holds, and a guessed name that does not
// exist still searches. Measured on the tuning half of
// scripts/testdata/words-devset.json with scripts/words-bench.py; stemming,
// column weights, a split-name column, a definitions-only second query and
// whole-file scoring did not help there and are not here.

const (
	rankPool      = 60  // matches re-ranked, whatever the caller's limit
	weakTail      = 0.3 // a hit below this fraction of the top score is dropped
	minRankedHits = 3   // hits the tail cut always leaves
	maxHintWords  = 6   // entries in each list of QueryWords
)

// functionWords are dropped from a query with nameStopWords: they rank nothing
// and dilute the word count. Separate because nameStopWords serves the name arm,
// which already refuses words this short.
var functionWords = map[string]bool{
	"a": true, "an": true, "is": true, "it": true, "of": true, "to": true,
	"in": true, "on": true, "or": true, "be": true, "by": true, "as": true,
	"at": true, "if": true, "no": true, "do": true, "so": true, "we": true,
}

// QueryWords is what a query names that the index does not hold, so a second
// query can be aimed: the words, and for each guessed identifier among them the
// nearest symbol name that does exist.
type QueryWords struct {
	NotFound []string
	Similar  []string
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

func functionWord(low string) bool { return functionWords[low] || nameStopWords[low] }

// rankFuzzy is FindFuzzy for a query of two or more words. A guessed identifier
// also matches its split words, and one no element holds matches the nearest
// existing name and its longest word. The score is bm25 times the share of the
// query's word weight the element holds, so two different words beat one word
// repeated; the weak tail is then dropped.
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
		return matches[:min(limit, len(matches))], ArmFTS5, err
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
	for i := minRankedHits; i < len(matches); i++ {
		if matches[i].Score > weakTail*matches[0].Score {
			matches = matches[:i]
			break
		}
	}
	return matches[:min(limit, len(matches))], ArmFTS5, nil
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

// QueryWords reports the words of query that no element of this project holds,
// and the nearest existing name for each guessed identifier among them.
func (s *Store) QueryWords(ctx context.Context, query string) (QueryWords, error) {
	var out QueryWords
	for _, t := range keywordTerms(query) {
		var one int
		err := s.db.QueryRowContext(ctx, `SELECT 1 FROM elements_fts
			JOIN code_elements ce ON ce.id = elements_fts.rowid
			WHERE elements_fts MATCH ? AND ce.project_id = ? LIMIT 1`, t.expr, s.project).Scan(&one)
		if err == nil {
			continue
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return QueryWords{}, err
		}
		if len(out.NotFound) < maxHintWords {
			out.NotFound = append(out.NotFound, t.word)
		}
		split := SplitIdentifier(t.word)
		if split == "" || len(out.Similar) >= maxHintWords {
			continue
		}
		name, err := s.similarName(ctx, split)
		if err != nil {
			return QueryWords{}, err
		}
		if name != "" && !slices.Contains(out.Similar, name) {
			out.Similar = append(out.Similar, name)
		}
	}
	return out, nil
}
