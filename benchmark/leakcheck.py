#!/usr/bin/env python3
"""Find private data in files before it leaves the machine.

    python3 -I benchmark/leakcheck.py [--deny FILE] [--allow FILE] PATH...

PATH is a file or a folder (.git is skipped, so are binary files). Private
terms come from LEAKCHECK_DENY (comma or newline separated), from the file
named by --deny or LEAKCHECK_DENY_FILE (one per line, outside the repository),
or both. A hit prints "path:line: kind" with the value masked. Exit status:
0 clean, 1 hit, 2 usage error.

The allow list (default: leakcheck-allow.txt beside this script) holds known
false hits as "path-glob kind reason", one per line.
"""

import argparse
import fnmatch
import ipaddress
import os
import re
import sys

HERE = os.path.dirname(os.path.abspath(__file__))
REPO = os.path.dirname(HERE)

# Account names that stand for "somebody", not for a person.
PLACEHOLDER_USERS = {"user", "username", "you", "name", "runner", "shared", "public", "example"}
HOME = re.compile(r"(?:(?<![\w.])/(?:Users|home)/|\b[A-Za-z]:(?:\\{1,2}|/)Users(?:\\{1,2}|/))([A-Za-z0-9._-]+)(?=[/\\\"'\s:),`]|$)")
EMAIL = re.compile(r"(?<![\w.+-])([A-Za-z0-9._%+-]+)@((?:[A-Za-z0-9-]+\.)+[A-Za-z]{2,})(?![\w-])")
TOKEN = re.compile(
    r"\bgh[pousr]_[A-Za-z0-9]{36,}|\bgithub_pat_[A-Za-z0-9_]{50,}|\bglpat-[A-Za-z0-9_-]{20,}"
    r"|\bsk-(?:ant-|proj-)?(?=[A-Za-z0-9_-]*\d)[A-Za-z0-9_-]{24,}|\bAKIA[0-9A-Z]{16}\b"
    r"|\bxox[abprs]-[A-Za-z0-9-]{20,}|\bAIza[0-9A-Za-z_-]{35}|\bhf_[A-Za-z0-9]{30,}"
    r"|\bATATT[A-Za-z0-9_=-]{20,}|\beyJ[A-Za-z0-9_-]{10,}\.eyJ[A-Za-z0-9_-]{10,}\.[A-Za-z0-9_-]{10,}"
    r"|-----BEGIN [A-Z ]*PRIVATE KEY-----"
)
IPV4 = re.compile(r"(?<![\w.])(?:\d{1,3}\.){3}\d{1,3}(?![\w.])")
PRIVATE_NETS = [ipaddress.ip_network(n) for n in ("10.0.0.0/8", "172.16.0.0/12", "192.168.0.0/16", "100.64.0.0/10")]
# A host after "://" or "@" with an internal suffix, or a bare name of three or
# more labels with one (code such as self.internal is not a host).
INTERNAL = re.compile(
    r"(?:://|@)(?:[A-Za-z0-9-]+\.)+(?:internal|corp|lan|intranet|consul|svc|local)(?![\w.-])"
    r"|(?<![\w./-])(?:[a-z0-9-]+\.){2,}(?:internal|corp|intranet|svc\.cluster\.local)(?![\w.(-])"
)


def is_email(m):
    local, domain = m.group(1).lower(), m.group(2).lower()
    if local in ("git", "noreply", "no-reply") or "noreply" in domain:
        return False
    if domain.endswith((".example", ".test", ".invalid", ".localhost")):
        return False
    return not re.search(r"(^|\.)example\.(com|org|net)$", domain)


def is_private_ip(m):
    try:
        ip = ipaddress.ip_address(m.group(0))
    except ValueError:
        return False
    return any(ip in net for net in PRIVATE_NETS)


RULES = (
    ("home-path", HOME, lambda m: m.group(1).lower() not in PLACEHOLDER_USERS and m.group(1).strip(".")),
    ("email", EMAIL, is_email),
    ("token", TOKEN, None),
    ("private-ip", IPV4, is_private_ip),
    ("internal-host", INTERNAL, None),
)


def find(line, deny):
    """Return the (kind, start, end) of every finding in line."""
    out = [(kind, m.start(), m.end()) for kind, rx, keep in RULES for m in rx.finditer(line) if not keep or keep(m)]
    for rx in deny:
        out += [("deny", m.start(), m.end()) for m in rx.finditer(line)]
    return out


def mask(text, spans):
    """Replace every span of text with stars; the value is never printed."""
    for _, start, end in spans:
        text = text[:start] + "*" * (end - start) + text[end:]
    return text


def deny_patterns(path):
    terms = re.split(r"[,\n]", os.environ.get("LEAKCHECK_DENY", ""))
    if path:
        real = os.path.realpath(path)
        if os.path.commonpath([real, os.path.realpath(REPO)]) == os.path.realpath(REPO):
            raise ValueError("the deny file must be outside the repository")
        with open(real, encoding="utf-8") as f:
            terms += f.read().splitlines()
    terms = [t.strip() for t in terms]
    return [re.compile(re.escape(t), re.IGNORECASE) for t in terms if t and not t.startswith("#")]


def allow_entries(path):
    entries = []
    if not os.path.exists(path):
        return entries
    with open(path, encoding="utf-8") as f:
        for n, line in enumerate(f, 1):
            line = line.strip()
            if not line or line.startswith("#"):
                continue
            parts = line.split(None, 2)
            if len(parts) < 3:
                raise ValueError(f"allow list line {n}: want path-glob, kind and reason")
            entries.append((parts[0], parts[1]))
    return entries


def files(paths):
    for p in paths:
        if os.path.isfile(p):
            yield p
        elif os.path.isdir(p):
            for root, dirs, names in os.walk(p):
                dirs[:] = sorted(d for d in dirs if d != ".git")
                for name in sorted(names):
                    full = os.path.join(root, name)
                    if os.path.isfile(full):
                        yield full
        else:
            raise ValueError("no such file or folder: one of the arguments")


def scan(paths, deny, allow):
    hits = []
    for path in files(paths):
        with open(path, "rb") as f:
            data = f.read()
        if b"\0" in data:
            continue
        shown = os.path.normpath(path)
        # Line 0 is the path itself.
        lines = [shown] + data.decode("utf-8", "replace").split("\n")
        for n, line in enumerate(lines):
            for kind in sorted({k for k, _, _ in find(line, deny)}):
                if not any(k == kind and fnmatch.fnmatch(shown, glob) for glob, k in allow):
                    hits.append((mask(shown, find(shown, deny)), n, kind))
    return hits


def main(argv):
    ap = argparse.ArgumentParser(description=__doc__.splitlines()[0])
    ap.add_argument("paths", nargs="+")
    ap.add_argument("--deny", default=os.environ.get("LEAKCHECK_DENY_FILE"))
    ap.add_argument("--allow", default=os.path.join(HERE, "leakcheck-allow.txt"))
    args = ap.parse_args(argv)
    try:
        deny = deny_patterns(args.deny)
        hits = scan(args.paths, deny, allow_entries(args.allow))
    except (OSError, ValueError) as err:
        # An OSError message carries the path, which may hold a private term.
        print(f"leakcheck: {err.strerror if isinstance(err, OSError) else err}", file=sys.stderr)
        return 2
    if not deny:
        print("leakcheck: no deny list, built-in patterns only", file=sys.stderr)
    for path, line, kind in hits:
        print(f"{path}:{line}: {kind} [masked]")
    print(f"leakcheck: {len(hits)} hit(s)", file=sys.stderr)
    return 1 if hits else 0


if __name__ == "__main__":
    sys.exit(main(sys.argv[1:]))
