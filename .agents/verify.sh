#!/bin/sh
# The check the stop gate runs when code changed: gofmt, vet, build, and
# the tests with -race. Needs no Rex.
exec sh scripts/smoke_test.sh
