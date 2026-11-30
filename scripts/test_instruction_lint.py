"""Tests for scripts/instruction_lint.py, using temp-dir fixtures.

Run from the repository root:

    python3 -m unittest scripts/test_instruction_lint.py -v

Standard library only.
"""

from __future__ import annotations

import contextlib
import io
import os
import sys
import tempfile
import unittest
from pathlib import Path

sys.path.insert(0, os.path.dirname(os.path.abspath(__file__)))

import instruction_lint  # noqa: E402

MAKEFILE = ".PHONY: go-build\ngo-build:\n\tgo build ./...\n"


class InstructionLintTest(unittest.TestCase):
    def lint(self, agents: str, claude: str = "# Pointer\n") -> list[str]:
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "Makefile").write_text(MAKEFILE)
            (root / "cmd").mkdir()
            (root / "cmd" / "main.go").write_text("package main\n")
            (root / "AGENTS.md").write_text(agents)
            (root / "CLAUDE.md").write_text(claude)
            return instruction_lint.lint(root)

    def test_valid_files_pass(self):
        agents = "Run `make go-build` then see `cmd/main.go` and `cmd/`.\n"
        self.assertEqual(self.lint(agents), [])

    def test_missing_make_target_fails(self):
        out = self.lint("Run `make nope`.\n")
        self.assertEqual(out, ["AGENTS.md:1: INSTR-01 make target 'nope' is not in the Makefile"])

    def test_make_target_in_fenced_block_checked(self):
        out = self.lint("```bash\nmake go-build\nmake gone  # x\n```\n")
        self.assertEqual(out, ["AGENTS.md:3: INSTR-01 make target 'gone' is not in the Makefile"])

    def test_prose_make_is_ignored(self):
        self.assertEqual(self.lint("Please make sure it works.\n"), [])

    def test_missing_path_fails(self):
        out = self.lint("See `cmd/missing.go`.\n")
        self.assertEqual(out, ["AGENTS.md:1: INSTR-02 path 'cmd/missing.go' does not exist"])

    def test_stale_path_under_root_dir_flagged(self):
        out = self.lint("See `cmd/sub/gone.go`.\n")
        self.assertEqual(out, ["AGENTS.md:1: INSTR-02 path 'cmd/sub/gone.go' does not exist"])

    def test_unknown_first_segment_ignored(self):
        self.assertEqual(self.lint("See `tools/list` and `src/` and `rest/`.\n"), [])

    def test_dot_dir_path_ignored(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / ".git").mkdir()
            (root / "Makefile").write_text(MAKEFILE)
            (root / "AGENTS.md").write_text("See `.git/logs/HEAD`.\n")
            (root / "CLAUDE.md").write_text("x\n")
            self.assertEqual(instruction_lint.lint(root), [])

    def test_path_line_suffix_and_anchor_stripped(self):
        self.assertEqual(self.lint("See `cmd/main.go:12-14` and `cmd/main.go#top`.\n"), [])

    def test_non_paths_ignored(self):
        agents = "Use `go test ./...`, `LEANKG_X=1`, `~/x/y`, `https://a/b`, `a|b`, `foo`, `other.go`, `github.com/x/y`.\n"
        self.assertEqual(self.lint(agents), [])

    def test_duplicate_line_across_files_reported(self):
        line = "Never paste personal host paths into commits."
        out = self.lint(f"{line}\n", f"x\n{line}\n")
        self.assertEqual(
            out,
            [f"CLAUDE.md:2: INSTR-03 duplicate of AGENTS.md:1: {line}"],
        )

    def test_short_and_fence_lines_not_duplicates(self):
        out = self.lint("```bash\n---\n", "```bash\n---\n")
        self.assertEqual(out, [])

    def test_main_exit_codes(self):
        with tempfile.TemporaryDirectory() as tmp:
            root = Path(tmp)
            (root / "Makefile").write_text(MAKEFILE)
            (root / "AGENTS.md").write_text("ok\n")
            (root / "CLAUDE.md").write_text("ok\n")
            with contextlib.redirect_stdout(io.StringIO()):
                self.assertEqual(instruction_lint.main([str(root)]), 0)
                (root / "AGENTS.md").write_text("`make nope`\n")
                self.assertEqual(instruction_lint.main([str(root)]), 1)


if __name__ == "__main__":
    unittest.main()
