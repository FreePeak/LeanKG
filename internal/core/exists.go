package core

import (
	"bytes"
	"cmp"
	"context"
	"fmt"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"sync"

	"github.com/FreePeak/LeanKG/internal/index"
	"github.com/FreePeak/LeanKG/internal/store"
)

// declaredShown caps the declarations a miss names.
const declaredShown = 3

// typeElements are the element types that can hold a member.
var typeElements = map[string]bool{"type": true, "class": true, "interface": true, "enum": true, "struct": true, "trait": true}

// notSymbols are the elements a file has whatever it declares.
var notSymbols = map[string]bool{"file": true, "module": true, "import": true, "directory": true, "package": true}

var identifier = regexp.MustCompile(`^[\p{L}_$][\p{L}\p{N}_$]*$`)

// MissName is Miss for a name asked as a symbol or, when unknown is nil, as a
// file. What the index does hold of it takes the place of the suggestions.
func (e *Engine) MissName(ctx context.Context, name string, unknown *UnknownSymbolError, resp map[string]any, style CompactStyle) (string, error) {
	what, suggestions := name, []string(nil)
	if unknown != nil {
		suggestions = unknown.Suggestions
	} else {
		what += " is not in the index"
	}
	truth, err := "", error(nil)
	if unknown != nil {
		truth = unknown.said
	}
	if truth == "" {
		truth, err = e.whatExists(ctx, name)
	}
	if err != nil {
		return "", err
	}
	if truth != "" {
		// A symbol of the name in another case stays as a hint.
		what, suggestions = name+"; "+truth, slices.DeleteFunc(slices.Clone(suggestions),
			func(qn string) bool { return !strings.EqualFold(seedName(qn), name) })
	}
	return e.Miss(ctx, what, suggestions, resp, style)
}

// whatExists says what there is of a name the index holds no element for: the
// file it names is indexed and declares nothing, or the type it starts with is
// declared, with its line. "" when there is nothing to say.
func (e *Engine) whatExists(ctx context.Context, name string) (string, error) {
	file, symbol, qualified := strings.Cut(name, "::")
	if !qualified {
		file, symbol = "", name
		if truth, err := e.emptyFile(ctx, name); err != nil || truth != "" {
			return truth, err
		}
	}
	parts := strings.Split(symbol, ".")
	if slices.ContainsFunc(parts, func(p string) bool { return !identifier.MatchString(p) }) {
		return "", nil
	}
	// A name that starts with a Go package is a Go name.
	only := ""
	if file == "" && len(parts) > 1 {
		records, err := e.st.Files(ctx)
		if err != nil {
			return "", err
		}
		if slices.ContainsFunc(records, func(r store.FileRecord) bool {
			return path.Ext(r.Path) == ".go" && path.Base(path.Dir(r.Path)) == parts[0]
		}) {
			only = "go"
		}
	}
	// The last part is a member of the one before it, or the type itself.
	n := len(parts)
	if n > 1 {
		at, err := e.declarations(ctx, parts[n-2], file, only, true)
		if err != nil || at != "" {
			return fmt.Sprintf("%s is declared at %s; %s is not an indexed member of it", parts[n-2], at, parts[n-1]), err
		}
	}
	at, err := e.declarations(ctx, parts[n-1], file, only, false)
	if err != nil || at == "" {
		return "", err
	}
	return fmt.Sprintf("%s is declared at %s and is not an indexed symbol, so the index holds no relations of it", parts[n-1], at), nil
}

// unindexedSpelling reports that seeds, found for asked, are all spelled in
// another case while the project declares asked itself and no element holds it:
// their answer is not the one asked for.
func (e *Engine) unindexedSpelling(ctx context.Context, asked string, seeds []string) (bool, error) {
	file, name, qualified := strings.Cut(strings.TrimSpace(asked), "::")
	if !qualified {
		file, name = "", file
	}
	if !identifier.MatchString(name) || !otherSpelling(asked, seeds) {
		return false, nil
	}
	at, err := e.declarations(ctx, name, file, "", false)
	return at != "", err
}

// emptyFile says that name is an indexed file that declares no symbol.
func (e *Engine) emptyFile(ctx context.Context, name string) (string, error) {
	if !e.looksLikeFile(name) && path.Ext(name) == "" {
		return "", nil
	}
	records, err := e.st.Files(ctx)
	if err != nil {
		return "", err
	}
	var found []string
	for _, r := range records {
		if r.Path == name {
			found = []string{name}
			break
		}
		if strings.HasSuffix(r.Path, "/"+name) {
			found = append(found, r.Path)
		}
	}
	if len(found) != 1 {
		return "", nil
	}
	els, err := e.st.ElementsInFile(ctx, found[0])
	if err != nil {
		return "", err
	}
	for _, el := range els {
		if !notSymbols[el.ElementType] {
			return "", nil
		}
	}
	return found[0] + " is indexed and holds no symbol", nil
}

// languageOf is the language family of a source file: what one name can mean.
func languageOf(file string) string {
	if index.IsScriptSource(file) {
		return "script"
	}
	return strings.TrimPrefix(path.Ext(file), ".")
}

// declarations is where the type called name is declared, in file when one is
// given, in the language only when one is. Declarations of several languages
// say nothing of which was meant, and none is named. It reads the type elements
// (indexed only), else the top-level declarations of the TypeScript and
// JavaScript sources: the index has no element for a plain value, or for what a
// "declare" block declares.
func (e *Engine) declarations(ctx context.Context, name, file, only string, indexed bool) (string, error) {
	in := func(f string) bool {
		return (file == "" || f == file || strings.HasSuffix(f, "/"+file)) && (only == "" || languageOf(f) == only)
	}
	var found []string
	if indexed {
		els, err := e.st.FindNamed(ctx, name)
		if err != nil {
			return "", err
		}
		for _, el := range els {
			if el.Name == name && typeElements[el.ElementType] && in(el.FilePath) {
				found = append(found, fmt.Sprintf("%s:%d", el.FilePath, el.LineStart))
			}
		}
	}
	// Without a language, the sources may declare the name in another one.
	held := map[string]bool{}
	for _, at := range found {
		f, _ := splitSite(at)
		held[languageOf(f)] = true
	}
	if (len(found) == 0 || file == "" && only == "") && e.projectDir != "" {
		records, err := e.st.Files(ctx)
		if err != nil {
			return "", err
		}
		decl := regexp.MustCompile(`(?m)^(?:export\s+)?(?:default\s+)?(?:declare\s+)?(?:abstract\s+)?(?:const\s+enum|interface|type|enum|class|namespace|const|let|var)\s+` +
			regexp.QuoteMeta(name) + `(?:$|[^\p{L}\p{N}_$])`)
		var mu sync.Mutex
		sideBySide(ctx, len(records), func(i int) {
			f := records[i].Path
			if !index.IsScriptSource(f) || held["script"] || !in(f) || !filepath.IsLocal(filepath.FromSlash(f)) {
				return
			}
			src, err := os.ReadFile(filepath.Join(e.projectDir, filepath.FromSlash(f)))
			if err != nil || !bytes.Contains(src, []byte(name)) {
				return
			}
			if at := decl.FindIndex(src); at != nil {
				mu.Lock()
				defer mu.Unlock()
				found = append(found, fmt.Sprintf("%s:%d", f, 1+bytes.Count(src[:at[0]], []byte("\n"))))
			}
		})
		if err := ctx.Err(); err != nil {
			return "", err
		}
	}
	if slices.ContainsFunc(found, func(at string) bool {
		a, _ := splitSite(at)
		b, _ := splitSite(found[0])
		return languageOf(a) != languageOf(b)
	}) {
		return "", nil
	}
	slices.SortFunc(found, func(a, b string) int {
		x, _ := splitSite(a)
		y, _ := splitSite(b)
		return cmp.Or(boolCompare(isTestPath(x), isTestPath(y)), cmp.Compare(a, b))
	})
	if n := len(found) - declaredShown; n > 0 {
		found = append(found[:declaredShown], fmt.Sprintf("%d more places", n))
	}
	return strings.Join(found, ", "), nil
}
