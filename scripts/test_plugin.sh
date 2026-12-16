#!/bin/sh
# Runs scripts/test_plugin.lua with `rex do` against a copy of the fixture
# home in testdata/home. Needs a running Rex server and a Rex pane (REX_BLOCK).
# It builds bin/rex-tracks, edits no config, and does not reload one.
#
#   sh scripts/test_plugin.sh
cd "$(dirname "$0")/.." || exit 1
REPO=$(pwd)
go build -o bin/rex-tracks . || exit 1

HOME_COPY=$(mktemp -d "${TMPDIR:-/tmp}/rex-tracks-home.XXXXXX") || exit 1
trap 'rm -rf "$HOME_COPY"' EXIT
cp -R testdata/home/. "$HOME_COPY" || exit 1

# The list is newest first by file time; set the five /work/alpha files.
C="$HOME_COPY/.claude/projects/-work-alpha"
P="$HOME_COPY/.pi/agent/sessions/--work-alpha--"
touch -t 202601100830 "$C"/55555555-*.jsonl
touch -t 202601100900 "$P"/*aaaaaaaa-*.jsonl
touch -t 202601101000 "$C"/11111111-*.jsonl
touch -t 202601101100 "$C"/22222222-*.jsonl
touch -t 202601101200 "$P"/*bbbbbbbb-*.jsonl

rex do scripts/test_plugin.lua repo="$REPO" binary="$REPO/bin/rex-tracks" \
  cwd=/work/alpha home="$HOME_COPY" expect=fixture || exit 1
rex do scripts/test_plugin.lua repo="$REPO" binary="$REPO/bin/rex-tracks" \
  cwd=/work/alpha home="$HOME_COPY" expect=fixture source=process || exit 1
rex do scripts/test_plugin.lua repo="$REPO" binary="$REPO/bin/rex-tracks" \
  cwd=/work/alpha home="$HOME_COPY" live=11111111-1111-4111-8111-111111111111 || exit 1
rex do scripts/test_plugin.lua repo="$REPO" binary="$REPO/bin/rex-tracks" \
  cwd=/work/alpha home="$HOME_COPY" expect=fixture live=11111111-1111-4111-8111-111111111111 stale=1 || exit 1
rex do scripts/test_plugin.lua repo="$REPO" binary="$REPO/bin/rex-tracks" \
  cwd=/work/alpha home="$HOME_COPY" expect=fixture action=recap
