package sources

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"net/url"
	"strings"
)

// RepositoryID identifies the repository dir belongs to without naming it: a
// hash of the origin URL, reduced to host and path so that no credential enters
// it and ssh and https clones agree, and of dir's place inside the checkout.
// "" when dir has no origin.
func RepositoryID(ctx context.Context, dir string) string {
	origin := originURL(ctx, dir)
	if origin == "" {
		return ""
	}
	prefix, _, err := runGit(ctx, dir, "rev-parse", "--show-prefix")
	if err != nil {
		return ""
	}
	sum := sha256.Sum256([]byte(normalizeOrigin(origin) + "\n" + strings.TrimSpace(prefix)))
	return hex.EncodeToString(sum[:])
}

// normalizeOrigin reduces a remote URL, scp form included, to "host/path".
func normalizeOrigin(raw string) string {
	var host, path string
	if u, err := url.Parse(raw); err == nil && (u.Host != "" || u.Scheme == "file") {
		host, path = u.Hostname(), u.Path
	} else if before, after, ok := strings.Cut(raw, ":"); ok && !strings.Contains(before, "/") {
		host, path = before[strings.LastIndex(before, "@")+1:], after
	} else {
		path = raw
	}
	return strings.ToLower(host) + "/" + strings.TrimSuffix(strings.Trim(path, "/"), ".git")
}
