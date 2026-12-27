#!/usr/bin/env python3
"""Behaviour questions against the keyword ladder, no embeddings and no model.

    python3 scripts/words-bench.py --binary <leankg> --corpus repo=<dir>=<home> \
        --corpus std=<dir>=<home> [--labels-project <dir>=<home>] [--json out.json]

Each corpus must already be indexed with its own LEANKG_HOME
(`leankg index --no-embed <dir>`), so word weights count that corpus alone; run
with a temporary HOME. Arms, one server call each unless said:
  q         the question
  syn       question + synonym words
  ident     question + guessed identifiers
  both      question + synonyms + identifiers
  retry     `ident`, then, only when that answer carries a `words` part, a second
            call with the offered words appended (tokens are the sum of both)
  rg        rg over the synonyms and identifiers, elements ranked by the number
            of distinct words in their lines, then by matching lines
A guessed identifier equal to an expected name is dropped before the run: the
guesses must not be the answer. --labels-project also scores
docs/retrieval-label-set.md and sampled exact names against that checkout.
"""

import argparse
import importlib.util
import json
import os
import re
import sqlite3
import statistics
import subprocess
import time

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("retrieval_bench", os.path.join(HERE, "retrieval-bench.py"))
rb = importlib.util.module_from_spec(spec)
spec.loader.exec_module(rb)

ARMS = ("q", "syn", "ident", "both", "retry", "rg")
DEPTH = 10


def ask(session, text):
    """(hits, words part, seconds, answer tokens) of one default-ladder query."""
    start = time.perf_counter()
    r = session.call("tools/call", {"name": "query", "arguments": {"query": text, "limit": DEPTH}})
    took = time.perf_counter() - start
    body = r["result"]["content"][0]["text"]
    answer = json.loads(body)
    return answer.get("hits", [])[:DEPTH], answer.get("words"), took, len(body.encode()) // 4


def rank_of(hits, expect):
    """1-based rank of the first expected element, 0 when absent."""
    for i, h in enumerate(hits, 1):
        for e in expect:
            if h.get("file_path") == e["file"] and h.get("name") == e["name"]:
                return i
    return 0


def offered(words_part):
    return list((words_part or {}).get("similar", []))


def store(home):
    return sqlite3.connect(f"file:{home}/leankg.db?mode=ro", uri=True)


def serve(binary, project, home):
    os.environ["LEANKG_HOME"] = home
    return rb.Session(binary, project)


def rg_arm(project, home, words):
    """Hits, seconds and the tokens of the raw rg output an agent would read."""
    db = store(home)
    els = {}
    for file, name, start, end in db.execute(
            "SELECT file_path, name, line_start, line_end FROM code_elements "
            "WHERE element_type NOT IN ('file','module','document','section') AND line_end - line_start < 200"):
        els.setdefault(file, []).append((start, end, name))
    db.close()
    argv = ["rg", "-n", "-i", "-F", "--no-heading", "-g", "!.leankg"]
    for w in words:
        argv += ["-e", w]
    began = time.perf_counter()
    out = subprocess.run(argv + ["."], cwd=project, capture_output=True, text=True, errors="replace").stdout
    took = time.perf_counter() - began
    seen = {}
    low = [w.lower() for w in words]
    for line in out.splitlines():
        parts = line.split(":", 2)
        if len(parts) != 3 or not parts[1].isdigit():
            continue
        path, n, text = parts[0].removeprefix("./"), int(parts[1]), parts[2].lower()
        inside = [(e - s, s, name) for s, e, name in els.get(path, []) if s <= n <= e]
        if not inside:
            continue
        _, start, name = min(inside)
        got = seen.setdefault((path, start, name), [set(), 0])
        got[0].update(w for w in low if w in text)
        got[1] += 1
    order = sorted(seen, key=lambda k: (-len(seen[k][0]), -seen[k][1], k))[:DEPTH]
    return [{"file_path": k[0], "name": k[2]} for k in order], took, len(out.encode()) // 4


def run(session, project, home, q):
    names = {e["name"].lower() for e in q["expect"]}
    idents = [w for w in q["identifiers"] if w.lower() not in names]
    texts = {"q": q["question"],
             "syn": " ".join([q["question"], *q["words"]]),
             "ident": " ".join([q["question"], *idents]),
             "both": " ".join([q["question"], *q["words"], *idents])}
    out, first = {}, None
    for arm, text in texts.items():
        hits, words, took, tokens = ask(session, text)
        out[arm] = {"rank": rank_of(hits, q["expect"]), "s": took, "tokens": tokens, "hinted": words is not None}
        if arm == "ident":
            first = (out[arm], offered(words))
    base, near = first
    out["retry"] = dict(base)
    if near:
        hits, words, took, tokens = ask(session, " ".join([texts["ident"], *near]))
        out["retry"] = {"rank": rank_of(hits, q["expect"]), "s": base["s"] + took,
                        "tokens": base["tokens"] + tokens, "hinted": True}
    hits, took, tokens = rg_arm(project, home, [*q["words"], *idents])
    out["rg"] = {"rank": rank_of(hits, q["expect"]), "s": took, "tokens": tokens, "hinted": False}
    return out


def summary(rows):
    n = len(rows)
    ranks = [r["rank"] for r in rows]
    secs = sorted(r["s"] for r in rows)
    return {"n": n,
            "hit1": sum(r == 1 for r in ranks), "hit5": sum(0 < r <= 5 for r in ranks),
            "mrr": sum(1 / r for r in ranks if r) / n,
            "p50ms": 1000 * statistics.median(secs), "p95ms": 1000 * secs[min(n - 1, int(0.95 * n))],
            "tokens": sum(r["tokens"] for r in rows) / n,
            "hinted": sum(r["hinted"] for r in rows)}


def line(label, s):
    return (f"{label:<22} n={s['n']:<3} hit@1={s['hit1']:<3} hit@5={s['hit5']:<3} mrr={s['mrr']:.3f} "
            f"p50={s['p50ms']:.0f}ms p95={s['p95ms']:.0f}ms tokens={s['tokens']:.0f} hinted={s['hinted']}")


def exact_names(home, count=100):
    """Every k-th function or method with a unique name: (name, expectation)."""
    db = store(home)
    rows = db.execute("SELECT name, MIN(file_path) FROM code_elements WHERE element_type IN ('function','method') "
                      "GROUP BY lower(name) HAVING COUNT(*) = 1 ORDER BY name").fetchall()
    db.close()
    return [(n, [{"file": f, "name": n}]) for n, f in rows[::max(1, len(rows) // count)]]


def labels_arm(binary, project, home):
    session = serve(binary, project, home)
    out = {}
    for label, pairs in (("labels", [(x.question, x.truth) for x in rb.load_labels()]),
                         ("exact names", None)):
        rows = []
        if pairs is None:
            for name, expect in exact_names(home):
                hits, words, took, tokens = ask(session, name)
                rows.append({"rank": rank_of(hits, expect), "s": took, "tokens": tokens, "hinted": words is not None})
        else:
            for question, qn in pairs:
                hits, words, took, tokens = ask(session, question)
                rank = next((i for i, h in enumerate(hits, 1) if h.get("qualified_name") == qn), 0)
                rows.append({"rank": rank, "s": took, "tokens": tokens, "hinted": words is not None, "qn": qn})
        out[label] = rows
    session.close()
    return out


def main():
    ap = argparse.ArgumentParser(description=__doc__, formatter_class=argparse.RawDescriptionHelpFormatter)
    ap.add_argument("--binary", required=True)
    ap.add_argument("--corpus", action="append", default=[], metavar="NAME=DIR=HOME",
                    help="a corpus name, its checkout and the LEANKG_HOME that indexed only it")
    ap.add_argument("--devset", default=os.path.join(HERE, "testdata", "words-devset.json"))
    ap.add_argument("--labels-project", metavar="DIR=HOME")
    ap.add_argument("--json")
    a = ap.parse_args()
    corpora = {c.split("=")[0]: c.split("=")[1:] for c in a.corpus}
    results = {}
    if corpora:
        with open(a.devset) as f:
            questions = json.load(f)["questions"]
        sessions = {c: serve(a.binary, *d) for c, d in corpora.items()}
        for q in questions:
            if q["corpus"] in sessions:
                results[q["id"]] = {"split": q["split"], "arms": run(sessions[q["corpus"]], *corpora[q["corpus"]], q)}
        for s in sessions.values():
            s.close()
        for split in ("tune", "held"):
            for arm in ARMS:
                rows = [r["arms"][arm] for r in results.values() if r["split"] == split]
                if rows:
                    print(line(f"{split} {arm}", summary(rows)))
    if a.labels_project:
        for label, rows in labels_arm(a.binary, *a.labels_project.split("=")).items():
            print(line(label, summary(rows)))
            results[label] = rows
    if a.json:
        with open(a.json, "w") as f:
            json.dump(results, f, indent=1)


if __name__ == "__main__":
    main()
