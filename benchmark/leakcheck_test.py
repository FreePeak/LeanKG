#!/usr/bin/env python3
"""Unit tests of leakcheck.py: python3 -I benchmark/leakcheck_test.py

Every private-looking value is assembled at run time, so that this file passes
the check itself. All of them are invented.
"""

import contextlib
import importlib.util
import io
import os
import tempfile
import unittest

HERE = os.path.dirname(os.path.abspath(__file__))
spec = importlib.util.spec_from_file_location("leakcheck", os.path.join(HERE, "leakcheck.py"))
leakcheck = importlib.util.module_from_spec(spec)
spec.loader.exec_module(leakcheck)

AT = "@"
BAD = {
    "home-path": ["/" + "Users/zzqx/src", "/" + "home/zzqx/.cfg", "C:" + "\\Users\\zzqx\\x"],
    "email": ["zz.qx" + AT + "nowhere-real.io"],
    "token": ["ghp_" + "a1" * 18, "AKIA" + "Z" * 16, "-----BEGIN " + "PRIVATE KEY-----"],
    "private-ip": ["10." + "1.2.3", "192." + "168.0.9"],
    "internal-host": ["http://db" + ".corp:5432", "api.zz" + ".internal"],
}
FINE = [
    "/" + "Users/<name>/x /home/runner/work $HOME/x",
    "a" + AT + "example.com bot" + AT + "users.noreply.github.com git" + AT + "github.com:o/r",
    "actions/checkout" + AT + "v4 127.0.0.1 8.8.8.8 version 10.1.2",
    "self.internal github.com/o/r/internal/core settings.local.json",
]


class LeakCheck(unittest.TestCase):
    def run_check(self, text, *args, env=None):
        with tempfile.TemporaryDirectory() as d:
            path = os.path.join(d, "in.txt")
            with open(path, "w") as f:
                f.write(text)
            out = io.StringIO()
            saved = dict(os.environ)
            os.environ.pop("LEAKCHECK_DENY", None)
            os.environ.pop("LEAKCHECK_DENY_FILE", None)
            os.environ.update(env or {})
            try:
                with contextlib.redirect_stdout(out), contextlib.redirect_stderr(out):
                    code = leakcheck.main([path, "--allow", os.path.join(d, "none"), *args])
            finally:
                os.environ.clear()
                os.environ.update(saved)
            return code, out.getvalue()

    def test_each_kind_is_found_and_masked(self):
        for kind, values in BAD.items():
            for value in values:
                code, out = self.run_check("first\nsee " + value + " here\n")
                self.assertEqual(code, 1, kind)
                self.assertIn(":2: " + kind + " [masked]", out)
                self.assertNotIn(value, out)
                self.assertNotIn("zzqx", out)

    def test_placeholders_pass(self):
        code, out = self.run_check("\n".join(FINE))
        self.assertEqual(code, 0, out)

    def test_deny_term_from_environment_and_file(self):
        code, out = self.run_check("by Zorblat ltd", env={"LEAKCHECK_DENY": "zorblat"})
        self.assertEqual(code, 1)
        self.assertNotIn("orblat", out)
        with tempfile.TemporaryDirectory() as d:
            deny = os.path.join(d, "deny")
            with open(deny, "w") as f:
                f.write("# comment\nzorblat\n")
            self.assertEqual(self.run_check("ZORBLAT", "--deny", deny)[0], 1)

    def test_deny_file_inside_the_repository_is_refused(self):
        self.assertEqual(self.run_check("x", "--deny", os.path.join(HERE, "README.md"))[0], 2)

    def test_allow_needs_a_reason(self):
        with tempfile.TemporaryDirectory() as d:
            allow = os.path.join(d, "allow")
            value = BAD["private-ip"][0]
            with open(allow, "w") as f:
                f.write("*in.txt private-ip\n")
            self.assertEqual(self.run_check(value, "--allow", allow)[0], 2)
            with open(allow, "w") as f:
                f.write("*in.txt private-ip made-up address\n")
            self.assertEqual(self.run_check(value, "--allow", allow)[0], 0)


if __name__ == "__main__":
    unittest.main()
