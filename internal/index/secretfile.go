package index

import (
	"fmt"
	"path/filepath"
	"slices"
	"strings"

	"golang.org/x/text/cases"
	"golang.org/x/text/language"

	"github.com/FreePeak/LeanKG/internal/errs"
)

// The one list of files a server never hands out or takes into the store. It
// extends the repository's own ignored secrets (.env*, *.key, *.p12, *.pfx,
// .mcp.json) with the usual credential stores. Dot files are not secret by
// themselves: CI workflows and linter configs stay readable.
var (
	secretDirs = []string{".git", ".ssh", ".aws", ".gnupg", ".kube"}
	// envTemplates are committed placeholders, as `!.env.example` says.
	envTemplates = []string{".env.example", ".env.sample", ".env.template", ".env.dist"}
	secretNames  = []string{
		".env", ".envrc", ".netrc", "_netrc", ".pgpass", ".my.cnf", ".npmrc", ".pypirc",
		".git-credentials", ".htpasswd", ".dockercfg", ".mcp.json", "settings.local.json",
		"kubeconfig", "id_rsa", "id_dsa", "id_ecdsa", "id_ed25519",
	}
	secretExts = []string{".env", ".key", ".pem", ".p12", ".pfx", ".jks", ".keystore", ".ppk", ".kdbx", ".tfstate", ".tfvars"}
	// secretStems are secret only as data: secrets.go and credentials.ts are
	// source code.
	secretStems = []string{"secret", "secrets", "credential", "credentials"}
	dataExts    = []string{"", ".json", ".yaml", ".yml", ".toml", ".ini", ".xml", ".properties", ".txt"}
	// variantExts are the data formats of secrets.<word>.<ext>; secrets_test.go
	// and secrets.test.ts stay source code.
	variantExts = []string{".json", ".yaml", ".yml", ".toml"}
	// backupExts end a copy that a tool or an editor leaves beside a file.
	backupExts = []string{".bak", ".old", ".orig", ".save", ".swp", ".swo", "~"}
	// placeholderWords make secrets.<word>.<ext> something that holds no secret.
	placeholderWords = []string{"example", "sample", "template", "dist", "schema", "scan"}
)

// originalName is the file that name is a copy of: name~, name.bak, name.bak.1
// and vim's .name.swp hold what name holds.
func originalName(name string) string {
	for {
		next := name
		if i := strings.LastIndexByte(next, '.'); i > 0 && strings.Trim(next[i+1:], "0123456789") == "" &&
			slices.Contains(backupExts, filepath.Ext(next[:i])) {
			next = next[:i]
		}
		for _, suffix := range backupExts {
			next = strings.TrimSuffix(next, suffix)
		}
		if next == name {
			return name
		}
		// vim hides its swap file, so the dot is not part of the name.
		if (strings.HasSuffix(name, ".swp") || strings.HasSuffix(name, ".swo")) && !slices.Contains(secretNames, next) {
			next = strings.TrimPrefix(next, ".")
		}
		name = next
	}
}

// placeholder reports whether the last word of stem marks a template, a schema,
// scanner settings or a translation (a two-letter language, with or without a
// region).
func placeholder(stem string) bool {
	word := strings.TrimPrefix(filepath.Ext(stem), ".")
	if slices.Contains(placeholderWords, word) {
		return true
	}
	lang, region, _ := strings.Cut(strings.ReplaceAll(word, "_", "-"), "-")
	if len(lang) != 2 || (region != "" && len(region) != 2) {
		return false
	}
	_, err := language.ParseBase(lang)
	return err == nil
}

// SecretPath reports whether the root-relative path rel names a secret-bearing
// file, under full Unicode case folding: a case-insensitive filesystem opens
// ".ssh" for a sharp s or a long s too, which lowercasing leaves alone. Every
// name above is ASCII, so no normalization form of them differs.
func SecretPath(rel string) bool {
	parts := strings.Split(cases.Fold().String(filepath.ToSlash(filepath.Clean(rel))), "/")
	for i, p := range parts {
		if slices.Contains(secretDirs, p) {
			return true
		}
		// .leankg is the server's own state (store, config, sessions), except
		// the ontology and shared memory a team commits there.
		if p == ".leankg" || strings.HasPrefix(p, ".leankg.") || strings.HasPrefix(p, ".leankg_") {
			if i+1 == len(parts) || (parts[i+1] != "ontology" && parts[i+1] != "memory") {
				return true
			}
		}
	}
	name := parts[len(parts)-1]
	original := originalName(name)
	ext := filepath.Ext(original)
	stem := strings.TrimSuffix(original, ext)
	first, _, _ := strings.Cut(original, ".")
	switch {
	case slices.Contains(envTemplates, name):
		return false
	case slices.Contains(secretNames, original), slices.Contains(secretExts, ext):
		return true
	case strings.HasPrefix(name, ".env."), strings.HasPrefix(name, ".env-"), strings.HasPrefix(name, ".env_"):
		return true
	case strings.HasPrefix(name, "leankg.db"), strings.HasSuffix(name, ".tfstate.backup"):
		return true
	case slices.Contains(secretStems, stem) && slices.Contains(dataExts, ext):
		return true
	case slices.Contains(secretStems, first) && slices.Contains(variantExts, ext) && !placeholder(stem):
		return true
	case ext == ".json" && (strings.HasPrefix(stem, "service-account") || strings.HasPrefix(stem, "serviceaccount")):
		return true
	}
	return original == "config.json" && len(parts) > 1 && parts[len(parts)-2] == ".docker"
}

// SecretFile is SecretPath for a file about to be opened: asked is the path the
// caller named and abs the file that would be read. Either one matching is
// enough, so a harmless-looking symlink to a secret file is refused too.
func SecretFile(root, asked, abs string) bool {
	if filepath.IsAbs(asked) {
		// Only the part below root counts: a root may itself live under .leankg.
		if rel, err := filepath.Rel(root, asked); err == nil && filepath.IsLocal(rel) {
			asked = rel
		} else {
			asked = filepath.Base(asked)
		}
	}
	if SecretPath(asked) {
		return true
	}
	if r, err := filepath.EvalSymlinks(root); err == nil {
		root = r
	}
	if r, err := filepath.EvalSymlinks(abs); err == nil {
		abs = r
	}
	rel, err := filepath.Rel(root, abs)
	return err != nil || SecretPath(rel)
}

// SecretRefusal is the answer for a secret-bearing file on every surface.
func SecretRefusal(path string) error {
	return errs.NewError(errs.PermissionDenied,
		fmt.Sprintf("%q may hold secrets, so LeanKG does not serve or import it", path),
		"read the file on the machine that holds it")
}
