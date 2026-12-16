#!/bin/sh
# Smoke test without a Rex server. It checks formatting, static analysis,
# the build, and every Go test under the race detector. The plugin's
# scratch test needs a Rex server and is not part of it: run
# scripts/test_plugin.sh.
#
#   sh scripts/smoke_test.sh
cd "$(dirname "$0")/.." || exit 1
FAIL=0

step() { # step NAME COMMAND...
  NAME=$1; shift
  printf '== %s\n' "$NAME"
  if "$@"; then echo "   ok"; else echo "   FAIL: $NAME"; FAIL=$((FAIL + 1)); fi
}

formatted() { [ -z "$(gofmt -l .)" ] || { gofmt -l .; return 1; }; }

step "gofmt"                 formatted
step "go vet"                go vet ./...
step "go build"              go build -o /dev/null .
step "go test -race"         go test -race -count=1 ./...

echo
if [ "$FAIL" = 0 ]; then echo "smoke test passed"; else echo "smoke test failed: $FAIL step(s)"; fi
[ "$FAIL" = 0 ]
