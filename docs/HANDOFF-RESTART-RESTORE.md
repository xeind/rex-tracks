# Handoff: move restart restore into rex-tracks

Written 2026-12-20 from a rex-pack session. Nothing here is built yet.

## Goal

The owner sees rex-tracks as the one tool for resuming agent sessions. Today
it does half of that job:

- **Built:** a picker. "Tracks: Resume a Session" lists past sessions for
  the focused pane's folder and reopens one in a split, or jumps to its pane
  when it is open. Claude Code and pi only (`internal/adapters/claude.go`,
  `pi.go`).
- **Not built:** bringing every agent pane back by itself after a Rex
  restart. That lives in a separate zsh script, `resume_rex_harnesses`, which
  must move into rex-tracks.

## Finish condition

1. `rex-tracks scan` and `rex-tracks command` replace the script, with Go
   tests for both.
2. `.zshrc` and the launch agent call `rex-tracks`; the old script is
   unused.
3. After one real Rex server restart, every agent pane that was open (Claude,
   pi, agy, Codex, OpenCode) is back in the same conversation.
4. README and `PLAN.md` describe both jobs.

## What exists now

| Part | Path |
| --- | --- |
| Script, zsh, 181 lines | `~/.dotfiles/.local/bin/resume_rex_harnesses`, linked from `~/.local/bin/` |
| Scan every 300 s | `~/Library/LaunchAgents/com.xein.resume-rex-harnesses.plist` (runs `resume_rex_harnesses scan`) |
| Restore at pane start | `~/.zshrc:3-19` runs `resume_rex_harnesses command` in a restored pane's first login shell when Rex resumed nothing, then `exec nu` with it |
| OpenCode hook | `~/.dotfiles/.config/opencode/resume-rex-harnesses/tui.js` calls `resume_rex_harnesses record` |
| State | `~/.local/state/resume-rex-harnesses/<block id>` (one argument per line), `<block id>.exited`, `server`, `previous_end` |
| Log | `~/Library/Logs/resume-rex-harnesses.log` |

**The script and the OpenCode folder are untracked in `~/.dotfiles`**
(`git status` shows `??`). Until this lands, a lost machine loses them.

Read the script's header first: it states why the tool exists and every rule
below.

## Behaviour to keep

- **Source of each command, in order:**
  1. Rex's own record: `program_resume_records`, the one with `chosen` and
     `trusted`. Covers Claude (Rex's hook) and pi (reports itself).
  2. Seen from outside, for agents that report nothing:
     - **claude:** `~/.claude/sessions/<pid>.json` → `sessionId`.
     - **agy:** `lsof -p PID`, folder `antigravity-cli/brain/<uuid>` →
       `agy --conversation <uuid>`.
     - **codex:** `lsof` for `~/.codex/sessions/**/rollout-*.jsonl`; else the
       rollout file whose start time is within 5 s before to 120 s after
       the process start → `codex resume <id>`.
  3. **opencode:** one server serves every pane, so its plugin calls
     `record --pid PID -- COMMAND...`.
- **Shutdown race.** On a Mac restart, macOS ends the agent about 10 s
  before the Rex server (measured by the script's author, Rex
  1.0.2-preview.1), and Rex drops a record 2 s after its program exits. So a
  harness that left its pane within 630 s (`grace_seconds`) of the server's
  last seen time counts as still running. One the user quit earlier stays
  closed. `server` and `previous_end` hold those times.
- **Only the pane's first shell restores** (parent is `login`), and only when
  Rex resumed nothing (`rex_argv` empty).
- One `rex do` Lua call per session reads every pane (`pane_report`), not one
  `rex` call per pane (that cost about 110 processes per scan).
- Writes go to a temporary file and are then moved into place, because a
  restored pane may read during a scan.

## Plan

1. **`rex-tracks scan` in Go.** Same state folder and file format, so the
   old `.zshrc` path keeps working during the switch. Reuse the existing
   Claude and pi adapters; add agy and Codex lookups from the script.
   - Check: Go tests with fixtures under `testdata/home`; one live scan whose
     records match `resume_rex_harnesses status`.
2. **`rex-tracks command` and `rex-tracks record`.** Same output and exit
   codes as the script.
   - Check: tests for "quit long ago" (exit 1, record removed) and "killed
     at shutdown" (prints the command).
3. **Prune.** The state folder holds about 250 records for about 10 open
   panes; nothing removes records for closed panes. Drop records whose block
   no longer exists on the running server.
   - Check: a test with a fake block list.
4. **Switch the hooks (needs approval: dotfiles and launchd).** Point
   `.zshrc`, the plist and `tui.js` at `rex-tracks`. Keep the old script until
   step 5 passes.
5. **Real restart.** Restart the Rex server with at least one pane each of
   Claude, pi, agy and Codex open. Confirm each returns to its conversation.
6. **Docs.** README and `PLAN.md` cover the picker and the restart restore.

## Later, not in this change

- Save on Rex events (`rex events --all --json`) instead of every 5 minutes;
  today a session started under 5 minutes before a restart is lost.
- Report OSC 7577 for agy and Codex so Rex restarts them itself, with the
  `.zshrc` path as fallback. raptorpack's `rex-resume`
  (github.com/evgeny-golubev/raptorpack, `rex-resume/report.lua`) does this;
  read its licence before borrowing code.
- Cursor (`cursor-agent --resume <chat>`).

## Constraints

- Rex facts for this repo: `~/dev/rex-fingers/docs/REX-FACTS.md` (30 s action
  limit, `rex.ui.pick` routes, remote hosts).
- Checks: `sh .agents/verify.sh` (gofmt, vet, build, tests with `-race`).
- No git writes, dotfile edits or launchd changes without approval.
