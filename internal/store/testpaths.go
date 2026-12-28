package store

// TestPaths is the one definition of a test path or a fixture: the literal
// patterns every search rung applies in SQL (ElementFilter.where) and every
// graph verb applies in Go (ElementFilter.Admits), and by which the indexer
// takes what a test gives a service tag as no part of what the project runs.
// The suffixes cover the test conventions of Go, JS/TS, Python, Java, Kotlin,
// C#, Swift and Ruby. A name that begins with "test_" in any directory counts
// as a test, a superset of Python's test_*.py.
var TestPaths = ElementFilter{
	ExcludePathContains: []string{"testdata", "/fixtures/", "/test/", "/tests/", "/__tests__/", "/spec/", "/test_"},
	ExcludePathPrefixes: []string{"test/", "tests/", "__tests__/", "spec/", "test_"},
	ExcludePathSuffixes: []string{
		"_test.go", "_test.py", "_spec.rb", "fixtures.js",
		".test.js", ".test.jsx", ".test.ts", ".test.tsx", ".test.mjs", ".test.cjs", ".test.mts", ".test.cts",
		".spec.js", ".spec.jsx", ".spec.ts", ".spec.tsx", ".spec.mjs", ".spec.cjs", ".spec.mts", ".spec.cts",
		"Test.java", "Tests.java", "Test.kt", "Tests.kt", "Test.cs", "Tests.cs", "Test.swift", "Tests.swift",
	},
}
