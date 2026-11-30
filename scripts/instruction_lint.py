#!/usr/bin/env python3
"""Lint the agent instruction files (AGENTS.md and CLAUDE.md) against the repo.

From the repository root:

    python3 scripts/instruction_lint.py

Rules (one finding per line, `<file>:<line>: <RULE-ID> <message>`):

    INSTR-01  a `make <target>` in a code span or fenced block is not a Makefile target
    INSTR-02  a backticked path whose first segment is a non-dot root directory
              of the repo, but which does not exist
    INSTR-03  a line of CLAUDE.md is an exact duplicate of a line of AGENTS.md
              (CLAUDE.md points at AGENTS.md, the source of truth)

Standard library only. Exits 0 when clean, 1 on findings.
"""

import os
import re
import sys
from pathlib import Path

ROOT = Path(os.path.dirname(os.path.dirname(os.path.abspath(__file__))))
FILES = ("AGENTS.md", "CLAUDE.md")
MIN_DUPLICATE_LEN = 20

SPAN = re.compile(r"`([^`\n]+)`")
MAKE_REF = re.compile(r"\bmake\s+([A-Za-z0-9_.-]+)")
MAKE_TARGET = re.compile(r"^([A-Za-z0-9_.% -]+?)\s*:(?!=)", re.MULTILINE)
LINE_SUFFIX = re.compile(r":\d+(?:-\d+)?$")
NOT_A_PATH = re.compile(r"[\s<>*{}$=|()\[\]]|^(~|/|-|https?:|github\.com/)|:\s")


def make_targets(root):
    text = (root / "Makefile").read_text()
    return {name for m in MAKE_TARGET.finditer(text) for name in m.group(1).split()}


def code_regions(lines):
    """Yield (lineno, text, fenced) for every line; fence markers are skipped."""
    fenced = False
    for n, line in enumerate(lines, 1):
        if line.lstrip().startswith("```"):
            fenced = not fenced
            continue
        yield n, line, fenced


def make_findings(name, lines, targets):
    for n, line, fenced in code_regions(lines):
        if fenced:
            chunks = [line.split(" #")[0]]
        else:
            chunks = SPAN.findall(line)
        for chunk in chunks:
            for target in MAKE_REF.findall(chunk):
                if target not in targets:
                    yield f"{name}:{n}: INSTR-01 make target '{target}' is not in the Makefile"


def path_candidate(span):
    span = LINE_SUFFIX.sub("", span.split("#")[0])
    if not span or NOT_A_PATH.search(span):
        return None
    return span if "/" in span else None


def is_root_dir(root, path):
    first = path.split("/")[0]
    return not first.startswith(".") and (root / first).is_dir()


def path_findings(name, lines, root):
    for n, line, fenced in code_regions(lines):
        if fenced:
            continue
        for span in SPAN.findall(line):
            path = path_candidate(span)
            if path and is_root_dir(root, path) and not (root / path.rstrip("/")).exists():
                yield f"{name}:{n}: INSTR-02 path '{path}' does not exist"


def significant(line):
    text = line.strip()
    if len(text) < MIN_DUPLICATE_LEN or set(text) <= set("-|: `"):
        return None
    return text


def duplicate_findings(agents_lines, claude_lines):
    first = {}
    for n, line in enumerate(agents_lines, 1):
        text = significant(line)
        if text:
            first.setdefault(text, n)
    for n, line in enumerate(claude_lines, 1):
        text = significant(line)
        if text in first:
            yield f"CLAUDE.md:{n}: INSTR-03 duplicate of AGENTS.md:{first[text]}: {text}"


def lint(root):
    root = Path(root)
    targets = make_targets(root)
    lines = {name: (root / name).read_text().splitlines() for name in FILES}
    findings = []
    for name in FILES:
        findings += make_findings(name, lines[name], targets)
        findings += path_findings(name, lines[name], root)
    findings += duplicate_findings(lines["AGENTS.md"], lines["CLAUDE.md"])
    return findings


def main(argv):
    root = Path(argv[0]) if argv else ROOT
    findings = lint(root)
    for finding in findings:
        print(finding)
    return 1 if findings else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
