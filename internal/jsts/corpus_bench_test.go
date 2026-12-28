//go:build unix

package jsts

import (
	"bytes"
	"io/fs"
	"os"
	"path/filepath"
	"regexp"
	"syscall"
	"testing"
)

// The parse cost on real code. LEANKG_BENCH_CORPUS is a list of repository
// roots, separated like PATH; without it the benchmark is skipped.
//
//	LEANKG_BENCH_CORPUS=/repo/a:/repo/b go test -run '^$' -bench Corpus ./internal/jsts/
//
// Each group is at most corpusFiles files, evenly spaced over the ones of its
// kind in the order of the walk. cpu-ns/op is user and system time.
const corpusFiles = 200

var (
	effectUse  = regexp.MustCompile(`from ['"]effect(/[^'"]*)?['"]`)
	effectWord = regexp.MustCompile(`Context\.(Tag|Service|GenericTag)|Effect\.Service|Layer\.`)
	objectBack = regexp.MustCompile(`return \(?\{|=> \(\{`)
	ofOrUse    = regexp.MustCompile(`\.(of|use)\(`)
)

func corpusKind(src []byte) string {
	switch {
	case effectUse.Match(src):
		if effectWord.Match(src) {
			return "effect"
		}
	case len(objectBack.FindAll(src, 3)) == 3:
		return "objects"
	case !objectBack.Match(src) && !ofOrUse.Match(src):
		return "plain"
	}
	return ""
}

type corpusFile struct {
	src        []byte
	jsx, typed bool
}

func corpus(b *testing.B) map[string][]corpusFile {
	roots := filepath.SplitList(os.Getenv("LEANKG_BENCH_CORPUS"))
	if len(roots) == 0 {
		b.Skip("LEANKG_BENCH_CORPUS is not set")
	}
	all := map[string][]corpusFile{}
	for _, root := range roots {
		err := filepath.WalkDir(root, func(p string, d fs.DirEntry, err error) error {
			if err != nil {
				return err
			}
			switch name := d.Name(); {
			case d.IsDir() && (name == "node_modules" || name == "dist" || name == "build" || name[0] == '.' && p != root):
				return fs.SkipDir
			case !d.Type().IsRegular() || filepath.Ext(name) != ".ts" && filepath.Ext(name) != ".tsx" || bytes.HasSuffix([]byte(name), []byte(".d.ts")):
				return nil
			}
			src, err := os.ReadFile(p)
			if err != nil || len(src) > 1<<18 {
				return err
			}
			if kind := corpusKind(src); kind != "" {
				all[kind] = append(all[kind], corpusFile{src, filepath.Ext(p) == ".tsx", true})
			}
			return nil
		})
		if err != nil {
			b.Fatal(err)
		}
	}
	for kind, files := range all {
		if n := len(files); n > corpusFiles {
			some := make([]corpusFile, corpusFiles)
			for i := range some {
				some[i] = files[i*n/corpusFiles]
			}
			all[kind] = some
		}
	}
	return all
}

func cpuTime() int64 {
	var u syscall.Rusage
	if syscall.Getrusage(syscall.RUSAGE_SELF, &u) != nil {
		return 0
	}
	return u.Utime.Nano() + u.Stime.Nano()
}

func BenchmarkCorpus(b *testing.B) {
	all := corpus(b)
	for _, kind := range []string{"plain", "objects", "effect"} {
		b.Run(kind, func(b *testing.B) {
			files, size := all[kind], 0
			for _, f := range files {
				size += len(f.src)
			}
			b.ReportAllocs()
			start := cpuTime()
			for b.Loop() {
				for _, f := range files {
					Parse(f.src, f.jsx, f.typed).Release()
				}
			}
			b.ReportMetric(float64(cpuTime()-start)/float64(b.N), "cpu-ns/op")
			b.ReportMetric(float64(len(files)), "files")
			b.ReportMetric(float64(size)/1024, "KiB")
		})
	}
}
