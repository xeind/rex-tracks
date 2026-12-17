<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-tracks-glass-rex-dark.png">
    <img src="assets/logo-tracks-glass-rex.png" width="144" alt="rex-tracks: a play button with a dinosaur's three claws on its back edge, in frosted glass on a tile in Rex's colours">
  </picture>
</p>

# rex-tracks

Lists the recent coding-agent sessions of the focused pane's folder, newest
first, in a Rex picker. A pick reopens the session in a new split.

A session that already runs in a pane on this Rex server comes first, marked
"open now" with the state its program reports, such as "working". A pick
moves to that pane instead of opening a second copy. The plugin finds such
panes by their resume records: a record whose command holds the session ID
as one argument, as in `claude --resume ID`.

Two parts: a Go program, `rex-tracks`, that reads the session files, and a
Lua plugin, `lua/rex-tracks/init.lua`, that shows the list in Rex. This
version reads `claude` (Claude Code) and `pi` sessions.

## Build from source

Needs Go 1.26 or newer.

```sh
go build -o bin/rex-tracks .
bin/rex-tracks protocol   # prints 3
```

## Configure

In your Rex config:

```lua
local tracks_dir = os.getenv("HOME") .. "/dev/rex-tracks"
local tracks = dofile(tracks_dir .. "/lua/rex-tracks/init.lua")
tracks.setup{
  binary = tracks_dir .. "/bin/rex-tracks",
  key = "alt+t",
}
```

The plugin defines two actions for the Command Palette:

- `rex_tracks`, "Tracks: Resume a Session", reopens the picked session, or
  moves to the pane that already runs it.
- `rex_tracks_recap`, "Tracks: Catch Me Up", opens a pane that shows the
  picked session's goal, last prompt, last reply, and git branch, and starts
  no agent. The pane stays open after the recap prints.

It binds no key unless you set `key` or `recap_key`. Run `rex keymap` first
to see that no other binding uses it.

## Configuration

Every option and its default. Unknown option names make `setup` error.

```lua
tracks.setup{
  binary = "",
  key = false,
  recap_key = false,
  limit = 20,
  split_direction = "right",
  agents = { "claude", "pi" },
}
```

| Option | Default | Meaning |
| --- | --- | --- |
| `binary` | `""` | Absolute path of the `rex-tracks` binary. Empty looks it up on `PATH`, which on the Rex server is `/usr/bin:/bin:/usr/sbin:/sbin` on a Mac and holds no `rex-tracks`. With an absolute path, `setup` checks the binary's protocol and logs a warning when it is older than the plugin. |
| `key` | `false` | Key that runs "Tracks: Resume a Session", such as `"alt+t"`. `false` binds nothing. |
| `recap_key` | `false` | Key that runs "Tracks: Catch Me Up". `false` binds nothing. |
| `limit` | `20` | Most sessions to list. A whole number of at least 1. |
| `split_direction` | `"right"` | Where the new pane goes, relative to the focused one: `"right"`, `"left"`, `"above"`, or `"below"`. |
| `agents` | `{ "claude", "pi" }` | Agents to list. This version reads `"claude"` and `"pi"`; another name is an error from the program. |

## The program

```sh
rex-tracks list --cwd DIR [--limit N] [--all] [--agents claude,pi]
rex-tracks open --session S --block B --cwd DIR --agent AGENT --id ID
                [--split right|left|above|below] [--recap] [--dry-run]
rex-tracks recap --cwd DIR --agent AGENT --id ID
rex-tracks protocol
rex-tracks version
```

`list` prints a JSON array, newest first, `[]` when there is nothing. A row:

```json
{"id": "...", "agent": "claude", "title": "...", "cwd": "/path",
 "updated_unix": 1797344892, "resume_argv": ["claude", "--resume", "..."]}
```

- `--cwd` is an absolute path or a `file://` URL, the form Rex reports a
  pane's folder in. `--all` lists the sessions of every folder instead.
- The program reads only the first and the last 64 KB of each file.
- The folder name in an agent's store is ambiguous (`/a/b-c` and `/a/b/c`
  share one), so each file's own `cwd` field decides.
- `updated_unix` is the file's modification time.
- A session with no prompt and no title is left out, and so is a Claude
  Code subagent (`isSidechain`) file.
- An ID is checked against a strict pattern before it goes into
  `resume_argv`. A session that fails the check is left out. Claude: a
  lower-case UUID. pi: 4 to 128 letters, digits, `.`, `_`, `-`, starting
  with a letter or a digit.
- `open` reopens one session: it checks `--id` against the same pattern,
  builds the resume command from the adapter of `--agent` (never from text
  the caller passes), and runs `rex split -s S -b B --split DIR --cwd DIR
  -- <resume command>` with no shell. It exits 2 and runs nothing on an
  unknown agent or an ID that fails the check. `--dry-run` prints the
  command, one quoted element each, and runs nothing.
- `recap` prints a session's first prompt, last prompt, last reply, and
  git branch (Claude only; a detached `HEAD` is left out). It reads the
  first and the last 1 MB of the file and cuts each text to 1,200
  characters. `open --recap` runs `rex split ... --keep-open -- rex-tracks
  recap ...` in place of the resume command.
- `open` finds `rex` itself, because the Rex server starts config actions
  with no `REX_BIN_DIR` and a `PATH` of `/usr/bin:/bin:/usr/sbin:/sbin`. The
  order: `$REX_BIN_DIR/rex`, `rex` on `PATH`, the Rex Server app's own
  `rex`, `~/.local/bin/rex`, `/usr/local/bin/rex`, `/usr/bin/rex`.
- The plugin passes these arguments to `open` as an argv. No shell string is
  built from a session ID, title, or path.

## Test

```sh
sh .agents/verify.sh        # gofmt, go vet, go build, go test -race
sh scripts/test_plugin.sh   # plugin against fixtures; needs a Rex pane
```

Tests use made-up sessions in `testdata/home`. They never read
`~/.claude` or `~/.pi`.
