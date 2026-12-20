<p align="center">
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-tracks-glass-rex-dark.png">
    <img src="assets/logo-tracks-glass-rex.png" width="144" alt="rex-tracks: a play button with a dinosaur's three claws on its back edge, in frosted glass on a tile in Rex's colours">
  </picture>
</p>

# rex-tracks

Resumes coding-agent sessions in Rex, in two ways:

- **A picker.** Lists the recent sessions of the focused pane's folder,
  newest first. A pick reopens the session in a new split.
- **Restart restore.** After a Rex server restart, each agent pane comes
  back in the conversation it held. See [Restart restore](#restart-restore).

A session that already runs in a pane on this Rex server comes first, marked
"open now" with the state its program reports, such as "working". A pick
moves to that pane instead of opening a second copy. The plugin finds such
panes by their resume records: a record whose `program` is the row's agent
and whose command holds the session ID as one argument, as in
`claude --resume ID` or `agy --conversation ID`. Checked live for `claude`,
`pi`, and `agy`; the `codex` and `opencode` records are unproven, because no
pane of either ran.

Two parts: a Go program, `rex-tracks`, that reads the session files, and a
Lua plugin, `lua/rex-tracks/init.lua`, that shows the list in Rex. This
version reads `claude` (Claude Code), `pi`, `codex`, `agy` (Antigravity CLI),
and `opencode` sessions.

## Build from source

Needs Go 1.26 or newer.

```sh
go build -o bin/rex-tracks .
bin/rex-tracks protocol   # prints 4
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
  agents = { "claude", "pi", "codex", "agy", "opencode" },
}
```

| Option | Default | Meaning |
| --- | --- | --- |
| `binary` | `""` | Absolute path of the `rex-tracks` binary. Empty looks it up on `PATH`, which on the Rex server is `/usr/bin:/bin:/usr/sbin:/sbin` on a Mac and holds no `rex-tracks`. With an absolute path, `setup` checks the binary's protocol and logs a warning when it is older than the plugin. |
| `key` | `false` | Key that runs "Tracks: Resume a Session", such as `"alt+t"`. `false` binds nothing. |
| `recap_key` | `false` | Key that runs "Tracks: Catch Me Up". `false` binds nothing. |
| `limit` | `20` | Most sessions to list. A whole number of at least 1. |
| `split_direction` | `"right"` | Where the new pane goes, relative to the focused one: `"right"`, `"left"`, `"above"`, or `"below"`. |
| `agents` | `{ "claude", "pi", "codex", "agy", "opencode" }` | Agents to list. This version reads `"claude"`, `"pi"`, `"codex"`, `"agy"`, and `"opencode"`; another name is an error from the program. |

## The program

```sh
rex-tracks list --cwd DIR [--limit N] [--all] [--agents claude,pi,codex,agy,opencode]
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
- The program reads only the first and the last 64 KB of each Claude and pi
  file. See [Where each agent keeps its sessions](#where-each-agent-keeps-its-sessions)
  for the other three.
- `list` asks every agent at the same time and waits at most 1.5 seconds
  for each one. An agent that fails or is slow costs one warning line on
  stderr and no rows; the others still answer.
- The folder name in an agent's store is ambiguous (`/a/b-c` and `/a/b/c`
  share one), so each file's own `cwd` field decides.
- `updated_unix` is the file's modification time.
- A session with no prompt and no title is left out, and so is a Claude
  Code subagent (`isSidechain`) file.
- An ID is checked against a strict pattern before it goes into
  `resume_argv`. A session that fails the check is left out. Claude: a
  lower-case UUID. pi: 4 to 128 letters, digits, `.`, `_`, `-`, starting
  with a letter or a digit. Codex and agy: a lower-case UUID. OpenCode:
  `ses_` and 8 to 64 letters and digits.
- `open` reopens one session: it checks `--id` against the same pattern,
  builds the resume command from the adapter of `--agent` (never from text
  the caller passes), and runs `rex split -s S -b B --split DIR --cwd DIR
  -- <resume command>` with no shell. It exits 2 and runs nothing on an
  unknown agent or an ID that fails the check. `--dry-run` prints the
  command, one quoted element each, and runs nothing.
- `recap` works for Claude and pi sessions only; `open --recap` and `recap`
  exit 2 for the other agents. It prints a session's first prompt, last
  prompt, last reply, and git branch (Claude only; a detached `HEAD` is left
  out). It reads the
  first and the last 1 MB of the file and cuts each text to 1,200
  characters. `open --recap` runs `rex split ... --keep-open -- rex-tracks
  recap ...` in place of the resume command.
- `open` finds `rex` itself, because the Rex server starts config actions
  with no `REX_BIN_DIR` and a `PATH` of `/usr/bin:/bin:/usr/sbin:/sbin`. The
  order: `$REX_BIN_DIR/rex`, `rex` on `PATH`, the Rex Server app's own
  `rex`, `~/.local/bin/rex`, `/usr/local/bin/rex`, `/usr/bin/rex`.
- The plugin passes these arguments to `open` as an argv. No shell string is
  built from a session ID, title, or path.

## Where each agent keeps its sessions

Measured on this Mac on 2026-12-20. Each parser skips lines and entries it
cannot read, and the agents' formats carry no version, so a new release can
break one of them.

| Agent | Source | Folder | Title | Resume command |
| --- | --- | --- | --- | --- |
| `claude` | `~/.claude/projects/<folder>/<id>.jsonl` | `cwd` in the file | last prompt, AI title, or first prompt | `claude --resume ID` |
| `pi` | `~/.pi/agent/sessions/--<folder>--/*.jsonl` | `cwd` in the header | session name or first prompt | `pi --session ID` |
| `codex` | `~/.codex/sessions/YYYY/MM/DD/rollout-<time>-<id>.jsonl` | `cwd` in the first line | first prompt | `codex resume ID` |
| `agy` | `~/.gemini/antigravity-cli/cache/conversation_metadata.json` | `WorkspaceURIs` | `Title`, else `Preview` | `agy --conversation ID` |
| `opencode` | `opencode session list --format json --standalone`, run in the folder | `directory` of the row | `title` | `opencode --session ID` |

- **Codex** starts each file with 220 to 290 KB of its own instructions, so
  the first prompt sits far past the first 64 KB. The first line (16 to
  32 KB) holds `id` and `cwd`; a file of another folder costs only that
  line. For a file of the folder, the program reads up to the first 1 MiB to
  find the first prompt, skipping Codex's own `# AGENTS.md instructions` and
  `<environment_context>` messages. A prompt past 1 MiB leaves the session
  out. A subagent's file (`thread_source` of `subagent`) is left out.
- **agy** keeps a conversation's folder in no file of its own. The one
  small metadata file that `agy conversations list` also uses names it, and
  the program reads all of it. Internal and archived conversations, and
  ones with no folder, no title, and no preview, are left out. A new
  conversation shows only after agy writes it to that file (unproven when
  that happens).
- **opencode** is found on the `PATH`, then in `~/.opencode/bin`,
  `~/.local/bin`, `/opt/homebrew/bin`, and `/usr/local/bin`, because the Rex
  server's `PATH` has none of them. The command lists one project at a
  time, so `--all` gives a warning and no OpenCode rows. A row counts when
  its `directory` is exactly the folder. `--standalone` keeps the command
  from starting OpenCode's background service.

## Restart restore

Rex resumes an agent after a restart only when the agent reported a resume
command to it: Claude Code (through Rex's hook) and pi do; agy and Codex do
not, so `scan` reports for them (see below). Rex also drops a record 2 seconds after its program exits, and on a Mac
restart macOS ends the agents about 10 seconds before the Rex server. So
rex-tracks keeps its own record of each pane.

```sh
rex-tracks scan                          # record what runs in every pane
rex-tracks watch                         # scan on Rex events, until stopped
rex-tracks command                       # print this pane's command, one argument per line
rex-tracks record --pid PID -- COMMAND...  # record this pane's command (OpenCode)
rex-tracks status                        # list the recorded panes
```

- **`scan`** reads every pane with one `rex do` per session. It takes Rex's
  own trusted resume record first. Otherwise it finds the conversation from
  outside: Claude from `~/.claude/sessions/<pid>.json`, agy from the
  `antigravity-cli/brain/<uuid>` folder it holds open, Codex from its
  rollout file, Cursor from its chat (see below). It also removes the records of panes the server no longer
  has, but only when every session answered in full, and never in the
  first scan of a new server.
- **Report to Rex.** For an agy or Codex pane found from outside (Rex has
  no trusted record for it), `scan` also tells Rex the resume command, so
  Rex restarts the agent itself. It reads the pane's `OSC7577_TOKEN` from
  the agent's environment with `ps -E`, and writes a signed OSC 7577 report
  (the [Program Resume Protocol](https://www.superlogical.com/rex/docs/build/program-resume))
  to the pane's terminal device, as raptorpack's rex-resume does.
  - It reports once for each pane, process and command, and remembers that
    in `BLOCK.reported`. It sends no second report to the same process when
    Rex rejects the first or marks it untrusted. A new process, such as the
    one Rex resumes after a restart, is reported again, because Rex keeps a
    record only while its process runs. A pane whose token it cannot read is tried again
    in the next scan.
  - A pane with a trusted record in Rex gets no report.
  - Rex trusts the report only when a rule allows the command. Rex has a
    rule for Codex. For agy, add this to `~/.config/rex/init.lua`, then run
    `rex config reload`:

    ```lua
    rex.set("resume.trust.agy", { command = { "agy", "--conversation", rex.match.uuid } })
    ```

    Without it Rex keeps the record with `untrusted_reason: no_rule` and
    restarts nothing. The record and the `.zshrc` fallback still work.
  - To check a pane, run `rex block call -b "$REX_BLOCK" program_resume_records`.
    `"trusted": true` means Rex will restart it.
- **Cursor.** `scan` treats a pane that runs `cursor-agent`, or `agent`, as
  Cursor and records `cursor-agent --resume <chat>`. The chat is found as
  raptorpack's rex-resume finds it. Cursor keeps each chat in
  `~/.cursor/chats/<md5 of the folder>/<chat>/store.db`, and `scan` reads
  its `meta` row with `sqlite3 -readonly`.
  - The chat named on the command line with `--resume <chat>` or
    `--resume=<chat>` wins, if that chat exists in the pane's folder.
  - Otherwise it takes the one chat in the process's folder created since
    the process started (2 s slack) that is not a subagent's. With two or
    more such chats, such as after `/new` or with two Cursor panes in one
    folder, it takes none and keeps the earlier record. Raptorpack takes
    the newest of them, which can give one chat to two panes.
  - Cursor creates a chat with the first prompt, so a new pane has no
    record until then.
  - `agent` is a common name. A pane counts as Cursor only when `scan`
    finds a Cursor chat for it; a machine with no `~/.cursor/chats` runs no
    probe for it.
  - The chat ID must be a lower-case UUID before it goes into the command.
  - `scan` sends no report to Rex for Cursor. Rex ships rules for `claude`,
    `codex` and `opencode` only, so a report would get `untrusted_reason:
    no_rule`. The record and the `.zshrc` fallback restore the pane. A report
    would help only with this rule in `~/.config/rex/init.lua`:

    ```lua
    rex.set("resume.trust.cursor", { command = { "cursor-agent", "--resume", rex.match.uuid } })
    ```

    Raptorpack's rex-resume sets the same rule and sends its own report.
- **`watch`** runs one scan at the start, then follows `rex events --all
  --json` and scans again after each event that can change what runs in a
  pane. It never exits by itself; stop it with SIGINT or SIGTERM. It logs
  one line per scan to stderr.
  - The events that count: a block created or closed, `process_changed`
    (the foreground process), `child_exited`, `program_resume_changed`, and
    a `program_status_changed` that shows another `app` in a pane. Most
    other events are client joins, resizes, and status updates of the
    same app. `rex do`, which `scan` runs,
    sends none of the counted ones, so `watch` does not trigger itself.
  - A scan runs 1 s after the last event of a burst, and at most 5 s after
    its first. A scan also runs every 5 minutes with no event.
  - When the stream ends or the server is down, `watch` waits 1 s, then 2 s,
    doubling up to 30 s, and connects again. After a reconnect it scans,
    because the server may be new. A stream that sent events resets the
    wait.
  - After it starts, each pane with an agent causes one extra scan, when
    its first status event arrives.
- **`command`** reads `REX_BLOCK` and exits 1 when the pane has nothing to
  resume. An agent that left its pane more than 630 seconds before the
  server's end was quit by the user, and stays closed.
- **`record`** is for OpenCode, whose one server serves every pane, so a
  scan cannot tell which session a pane shows. Its TUI plugin calls it.

State lives in `~/.local/state/resume-rex-harnesses`, or
`RESUME_REX_HARNESSES_STATE`: one file per pane, named by block ID, with one
argument per line. `BLOCK.exited` and `BLOCK.reported` sit beside it.

Three hooks run it on this Mac:

| Hook | Where |
| --- | --- |
| `watch`, kept running | `~/Library/LaunchAgents/com.xein.resume-rex-harnesses.plist` |
| `command` in a restored pane's first login shell, when Rex resumed nothing | `~/.zshrc` |
| `record` for OpenCode | `~/.config/opencode/resume-rex-harnesses/tui.js` |

## Test

```sh
sh .agents/verify.sh        # gofmt, go vet, go build, go test -race
sh scripts/test_plugin.sh   # plugin against fixtures; needs a Rex pane
```

Tests use made-up sessions in `testdata/home`, and a stand-in `opencode`
script. They never read `~/.claude`, `~/.pi`, `~/.codex`, `~/.gemini`, or
OpenCode's data, and they never run the real `opencode`.
