<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-tracks-glass-rex-dark.png">
    <img src="assets/logo-tracks-glass-rex.png" width="144" alt="rex-tracks: a play button with a dinosaur's three claws on its back edge, in frosted glass on a tile in Rex's colours">
  </picture>
</p>

# rex-tracks

Pick up where your coding agents left off, inside [Rex](https://www.superlogical.com/rex).

rex-tracks reads the sessions of five coding agents: Claude Code, pi,
Codex, Antigravity CLI (`agy`) and OpenCode. It does three things with them:

- **Resume a session.** Press a key and pick from the recent sessions of
  the focused pane's folder, newest first. The pick reopens in a new split.
  If the session already runs in a pane, it is marked "open now" with its
  state, such as "working", and the pick moves you to that pane instead of
  opening a second copy.
- **Catch me up.** Open a pane that shows a past session's goal, last
  prompt, last reply and git branch, without starting the agent.
- **Restart restore.** After the Rex server restarts, each agent pane comes
  back in the conversation it held. See [Restart restore](#restart-restore).

It has two parts: a Go program, `rex-tracks`, that reads the session files,
and a Lua plugin, `lua/rex-tracks/init.lua`, that shows the list in Rex.

## Install

Build the program. It needs Go 1.26 or newer.

```sh
go build -o bin/rex-tracks .
bin/rex-tracks protocol   # prints 4
```

Then load the plugin in your Rex config:

```lua
local tracks_dir = os.getenv("HOME") .. "/dev/rex-tracks"
local tracks = dofile(tracks_dir .. "/lua/rex-tracks/init.lua")
tracks.setup{
  binary = tracks_dir .. "/bin/rex-tracks",
  key = "alt+t",
}
```

Set `binary` to an absolute path. The Rex server looks programs up on
`/usr/bin:/bin:/usr/sbin:/sbin` on a Mac, which holds no `rex-tracks`.

## Use

The plugin adds two actions to the Command Palette:

| Action | What it does |
| --- | --- |
| "Tracks: Resume a Session" (`rex_tracks`) | Reopens the picked session, or moves to the pane that already runs it. |
| "Tracks: Catch Me Up" (`rex_tracks_recap`) | Opens a pane with the picked session's goal, last prompt, last reply and git branch. It starts no agent, and the pane stays open after the recap prints. |

Neither has a key unless you set `key` or `recap_key`. Run `rex keymap`
first to check that no other binding uses the key.

### Options

Every option and its default. An unknown option name makes `setup` fail.

| Option | Default | Meaning |
| --- | --- | --- |
| `binary` | `""` | Absolute path of the `rex-tracks` binary. Empty looks it up on `PATH`. With an absolute path, `setup` checks the binary's protocol and logs a warning when it is older than the plugin. |
| `key` | `false` | Key for "Tracks: Resume a Session", such as `"alt+t"`. `false` binds nothing. |
| `recap_key` | `false` | Key for "Tracks: Catch Me Up". `false` binds nothing. |
| `limit` | `20` | Most sessions to list. A whole number of at least 1. |
| `split_direction` | `"right"` | Where the new pane goes, relative to the focused one: `"right"`, `"left"`, `"above"` or `"below"`. |
| `agents` | `{ "claude", "pi", "codex", "agy", "opencode" }` | Agents to list. Any other name is an error from the program. |

## How it finds sessions

Each agent keeps its sessions in its own place and format. These were
measured on macOS on 2026-12-20. The formats carry no version, so a new
release of an agent can break its reader. Each reader skips lines and
entries it cannot read.

| Agent | Source | Folder | Title | Resume command |
| --- | --- | --- | --- | --- |
| `claude` | `~/.claude/projects/<folder>/<id>.jsonl` | `cwd` in the file | last prompt, AI title, or first prompt | `claude --resume ID` |
| `pi` | `~/.pi/agent/sessions/--<folder>--/*.jsonl` | `cwd` in the header | session name or first prompt | `pi --session ID` |
| `codex` | `~/.codex/sessions/YYYY/MM/DD/rollout-<time>-<id>.jsonl` | `cwd` in the first line | first prompt | `codex resume ID` |
| `agy` | `~/.gemini/antigravity-cli/cache/conversation_metadata.json` | `WorkspaceURIs` | `Title`, else `Preview` | `agy --conversation ID` |
| `opencode` | `opencode session list --format json --standalone`, run in the folder | `directory` of the row | `title` | `opencode --session ID` |

- **Claude and pi.** The program reads only the first and the last 64 KB
  of each file.
- **Codex** starts each file with 220 to 290 KB of its own instructions, so
  the first prompt sits far past the first 64 KB. The first line (16 to
  32 KB) holds `id` and `cwd`, so a file of another folder costs only that
  line. For a file of the folder, the program reads up to the first 1 MiB to
  find the first prompt, skipping Codex's own `# AGENTS.md instructions` and
  `<environment_context>` messages. A prompt past 1 MiB leaves the session
  out. A subagent's file (`thread_source` of `subagent`) is left out.
- **agy** names a conversation's folder in no file of its own. The program
  reads the one small metadata file that `agy conversations list` also
  uses. Internal and archived conversations are left out, and so are ones
  with no folder, no title and no preview. A new conversation shows only
  after agy writes it to that file (when that happens is unproven).
- **opencode** is found on the `PATH`, then in `~/.opencode/bin`,
  `~/.local/bin`, `/opt/homebrew/bin` and `/usr/local/bin`, because the Rex
  server's `PATH` has none of them. The command lists one project at a
  time, so `--all` gives a warning and no OpenCode rows. A row counts when
  its `directory` is exactly the folder. `--standalone` keeps the command
  from starting OpenCode's background service.

The folder name in an agent's store is ambiguous: `/a/b-c` and `/a/b/c`
share one. So each file's own `cwd` field decides which folder a session
belongs to.

**Open panes.** The plugin finds a session that already runs in a pane by
the pane's Rex resume record: a record whose `program` is the row's agent
and whose command holds the session ID as one argument, as in
`claude --resume ID` or `agy --conversation ID`. This is checked live for
`claude`, `pi` and `agy`. The `codex` and `opencode` records are unproven,
because no pane of either has run.

## Restart restore

Rex resumes an agent after a restart only when the agent reported a resume
command to it. Claude Code (through Rex's hook) and pi do. agy and Codex do
not, so rex-tracks reports for them. Rex also drops a record 2 seconds
after its program exits, and on a Mac restart macOS ends the agents about
10 seconds before the Rex server. So rex-tracks keeps its own record of
each pane.

```sh
rex-tracks scan                            # record what runs in every pane
rex-tracks watch                           # scan on Rex events, until stopped
rex-tracks command                         # print this pane's command, one argument per line
rex-tracks record --pid PID -- COMMAND...  # record this pane's command (OpenCode)
rex-tracks status                          # list the recorded panes
```

### Setting it up

Three hooks run it. The author's setup, as an example:

| Hook | Where |
| --- | --- |
| `watch`, kept running | a launchd agent, `~/Library/LaunchAgents/com.xein.resume-rex-harnesses.plist` |
| `command` in a restored pane's first login shell, when Rex resumed nothing | `~/.zshrc` |
| `record` for OpenCode | an OpenCode TUI plugin, `~/.config/opencode/resume-rex-harnesses/tui.js` |

For agy, Rex trusts the report only with this rule in
`~/.config/rex/init.lua` (run `rex config reload` after adding it). Rex
already has a rule for Codex.

```lua
rex.set("resume.trust.agy", { command = { "agy", "--conversation", rex.match.uuid } })
```

Without it, Rex keeps the record with `untrusted_reason: no_rule` and
restarts nothing. The rex-tracks record and the `.zshrc` fallback still
work. To check a pane, run
`rex block call -b "$REX_BLOCK" program_resume_records`; `"trusted": true`
means Rex will restart it.

State lives in `~/.local/state/resume-rex-harnesses`, or in
`RESUME_REX_HARNESSES_STATE`: one file per pane, named by block ID, with
one argument per line. `BLOCK.exited` and `BLOCK.reported` sit beside it.

### scan

`scan` reads every pane with one `rex do` per session. It takes Rex's own
trusted resume record first. Otherwise it finds the conversation from
outside:

- Claude from `~/.claude/sessions/<pid>.json`
- agy from the `antigravity-cli/brain/<uuid>` folder it holds open
- Codex from its rollout file
- Cursor from its chat (see [Cursor](#cursor))

It also removes the records of panes the server no longer has, but only
when every session answered in full, and never in the first scan of a new
server.

**Reporting to Rex.** For an agy or Codex pane found from outside, `scan`
also tells Rex the resume command, so Rex restarts the agent itself. It
reads the pane's `OSC7577_TOKEN` from the agent's environment with `ps -E`,
and writes a signed OSC 7577 report (the
[Program Resume Protocol](https://www.superlogical.com/rex/docs/build/program-resume))
to the pane's terminal device, as raptorpack's rex-resume does.

- It reports once for each pane, process and command, and remembers that
  in `BLOCK.reported`. It sends no second report to the same process when
  Rex rejects the first or marks it untrusted.
- A new process, such as the one Rex resumes after a restart, is reported
  again, because Rex keeps a record only while its process runs.
- A pane whose token it cannot read is tried again in the next scan.
- A pane with a trusted record in Rex gets no report.

### Cursor

`scan` treats a pane that runs `cursor-agent`, or `agent`, as Cursor and
records `cursor-agent --resume <chat>`. It finds the chat as raptorpack's
rex-resume does. Cursor keeps each chat in
`~/.cursor/chats/<md5 of the folder>/<chat>/store.db`, and `scan` reads its
`meta` row with `sqlite3 -readonly`.

- The chat named on the command line with `--resume <chat>` or
  `--resume=<chat>` wins, if that chat exists in the pane's folder.
- Otherwise it takes the one chat in the process's folder created since
  the process started (2 s slack) that is not a subagent's. With two or
  more such chats, such as after `/new` or with two Cursor panes in one
  folder, it takes none and keeps the earlier record. Raptorpack takes the
  newest of them, which can give one chat to two panes.
- Cursor creates a chat with the first prompt, so a new pane has no record
  until then.
- `agent` is a common name. A pane counts as Cursor only when `scan` finds
  a Cursor chat for it. A machine with no `~/.cursor/chats` runs no probe
  for it.
- The chat ID must be a lower-case UUID before it goes into the command.
- `scan` sends Rex no report for Cursor. Rex ships rules for `claude`,
  `codex` and `opencode` only, so a report would get
  `untrusted_reason: no_rule`. The record and the `.zshrc` fallback restore
  the pane. A report would help only with this rule in
  `~/.config/rex/init.lua`, which raptorpack's rex-resume also sets:

  ```lua
  rex.set("resume.trust.cursor", { command = { "cursor-agent", "--resume", rex.match.uuid } })
  ```

### watch

`watch` runs one scan at the start, then follows `rex events --all --json`
and scans again after each event that can change what runs in a pane. It
never exits by itself; stop it with SIGINT or SIGTERM. It logs one line per
scan to stderr.

- The events that count: a block created or closed, `process_changed` (the
  foreground process), `child_exited`, `program_resume_changed`, and a
  `program_status_changed` that shows another `app` in a pane. Most other
  events are client joins, resizes and status updates of the same app.
  `rex do`, which `scan` runs, sends none of the counted ones, so `watch`
  does not trigger itself.
- A scan runs 1 s after the last event of a burst, and at most 5 s after
  its first. A scan also runs every 5 minutes with no event.
- When the stream ends or the server is down, `watch` waits 1 s, then 2 s,
  doubling up to 30 s, and connects again. After a reconnect it scans,
  because the server may be new. A stream that sent events resets the wait.
- After it starts, each pane with an agent causes one extra scan, when its
  first status event arrives.

### command and record

`command` reads `REX_BLOCK` and exits 1 when the pane has nothing to
resume. An agent that left its pane more than 630 seconds before the
server's end was quit by the user, and stays closed.

`record` is for OpenCode, whose one server serves every pane, so a scan
cannot tell which session a pane shows. Its TUI plugin calls it.

## Command reference

```sh
rex-tracks list --cwd DIR [--limit N] [--all] [--agents claude,pi,codex,agy,opencode]
rex-tracks open --session S --block B --cwd DIR --agent AGENT --id ID
                [--split right|left|above|below] [--recap] [--dry-run]
rex-tracks recap --cwd DIR --agent AGENT --id ID
rex-tracks protocol
rex-tracks version
```

### list

`list` prints a JSON array, newest first, or `[]` when there is nothing. A
row:

```json
{"id": "...", "agent": "claude", "title": "...", "cwd": "/path",
 "updated_unix": 1797344892, "resume_argv": ["claude", "--resume", "..."]}
```

- `--cwd` is an absolute path or a `file://` URL, the form Rex reports a
  pane's folder in. `--all` lists the sessions of every folder instead.
- `list` asks every agent at the same time and waits at most 1.5 seconds
  for each one. An agent that fails or is slow costs one warning line on
  stderr and no rows; the others still answer.
- `updated_unix` is the file's modification time.
- A session with no prompt and no title is left out, and so is a Claude
  Code subagent (`isSidechain`) file.
- An ID is checked against a strict pattern before it goes into
  `resume_argv`, and a session that fails the check is left out. Claude,
  Codex and agy: a lower-case UUID. pi: 4 to 128 letters, digits, `.`, `_`
  and `-`, starting with a letter or a digit. OpenCode: `ses_` and 8 to 64
  letters and digits.

### open

`open` reopens one session. It checks `--id` against the same pattern,
builds the resume command from the adapter of `--agent` (never from text
the caller passes), and runs
`rex split -s S -b B --split DIR --cwd DIR -- <resume command>` with no
shell.

- It exits 2 and runs nothing on an unknown agent or an ID that fails the
  check.
- `--dry-run` prints the command, one quoted element each, and runs
  nothing.
- `--recap` runs `rex split ... --keep-open -- rex-tracks recap ...` in
  place of the resume command.
- It finds `rex` itself, because the Rex server starts config actions with
  no `REX_BIN_DIR` and a `PATH` of `/usr/bin:/bin:/usr/sbin:/sbin`. The
  order: `$REX_BIN_DIR/rex`, `rex` on `PATH`, the Rex Server app's own
  `rex`, `~/.local/bin/rex`, `/usr/local/bin/rex`, `/usr/bin/rex`.
- The plugin passes its arguments to `open` as an argv. No shell string is
  built from a session ID, title or path.

### recap

`recap` works for Claude and pi sessions only; `open --recap` and `recap`
exit 2 for the other agents. It prints a session's first prompt, last
prompt, last reply and git branch (Claude only; a detached `HEAD` is left
out). It reads the first and the last 1 MB of the file and cuts each text
to 1,200 characters.

## Test

```sh
sh .agents/verify.sh        # gofmt, go vet, go build, go test -race
sh scripts/test_plugin.sh   # plugin against fixtures; needs a Rex pane
```

Tests use made-up sessions in `testdata/home` and a stand-in `opencode`
script. They never read `~/.claude`, `~/.pi`, `~/.codex`, `~/.gemini` or
OpenCode's data, and they never run the real `opencode`.
