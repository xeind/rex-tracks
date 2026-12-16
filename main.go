// rex-tracks lists the recent coding-agent sessions of a folder, newest
// first, for the rex-tracks Lua plugin to show in a Rex picker.
//
// The program is in internal/cli. This file is the whole of package main,
// so that go install github.com/xeind/rex-tracks@TAG builds it.
package main

import "github.com/xeind/rex-tracks/internal/cli"

func main() { cli.Main() }
