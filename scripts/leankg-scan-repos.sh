#!/usr/bin/env bash
# scripts/leankg-scan-repos.sh - list the git repositories in the served scope.
#
# SCOPE (the rule of 2026-10-13): LeanKG runs only under ~/work/freepeak.
# ~/work/other-repo is served by svc-p10, its own graph server, and must never enter the
# LeanKG fleet. The live copy of this script scanned $HOME/work, so every git
# repo under ~/work joined the fleet: 287 repos, 231 of them the ~/work/other-repo
# company code that was never in scope.
#
# There is no default root: LEANKG_SCAN_ROOT or argv[1] must name it, so the
# scope is always a deliberate choice.
#
# Output: the repository directories, comma-separated, no trailing comma.
set -euo pipefail

SCAN_ROOT="${1:-${LEANKG_SCAN_ROOT:?set LEANKG_SCAN_ROOT or pass the scan root as the first argument}}"

if [ ! -d "$SCAN_ROOT" ]; then
  echo "leankg-scan-repos: scan root does not exist: $SCAN_ROOT" >&2
  exit 1
fi

find "$SCAN_ROOT" -maxdepth 4 -name .git -type d 2>/dev/null \
  | sed 's|/\.git$||' \
  | sort \
  | tr '\n' ',' \
  | sed 's/,$//'
