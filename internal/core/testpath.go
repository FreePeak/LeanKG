package core

// IsTestPath reports whether p is a test file or a fixture, by the one rule
// every search and graph answer applies.
func IsTestPath(p string) bool { return isTestPath(p) }
