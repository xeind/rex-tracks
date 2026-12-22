-- Scratch test of lua/rex-tracks/init.lua, run by `rex do`. It touches no
-- config and does not reload one. It loads the plugin, calls setup with the
-- built binary, and runs the rex_tracks action with these stubs:
--
--   rex.block.call "pwd"  returns the folder in cwd=, as a file:// URL;
--                         with source=process it returns {} and "process"
--                         returns the folder as foreground.cwd
--   rex.ui.pick           records the items and picks the first one
--   rex.exec "open"       records the rex-tracks open argv and runs nothing
--   rex.call, rex.client.queue, and the terminal's program_resume_records
--                         and program_status fake one server with one pane;
--                         with live=ID that pane runs the session ID, and the
--                         script checks that a pick moves there; stale=1
--                         adds that the agent has exited, so nothing moves
--   rex.log               records the warnings; with warning=TEXT the program's
--                         list also writes TEXT to stderr, and the script
--                         checks that it is logged
--
-- rex.exec of rex-tracks list is real; rex-tracks open is recorded, then
-- run once more with --dry-run, which runs no rex. rex.ui.pick returns nil,
-- "unsupported" in a script (docs/REX-FACTS.md of rex-fingers), hence the
-- stub.
--
--   rex do scripts/test_plugin.lua repo=$PWD binary=$PWD/bin/rex-tracks \
--     cwd=/work/alpha home=$PWD/testdata/home-copy expect=fixture
--   rex do scripts/test_plugin.lua repo=$PWD binary=$PWD/bin/rex-tracks \
--     cwd=/Users/me/dev/project
--
-- home= is passed to the program as --home, for fixtures. With
-- expect=fixture the script checks the exact rows of testdata/home, which
-- needs file times that fixtures.Home sets; otherwise it checks only the
-- shape of the argv. It prints the argv it would run, with the session ID
-- masked.
local args = rex.args
assert(args.repo and args.binary and args.cwd, "need repo=, binary=, and cwd=")

local ctx = {
  session_id = args.session or "session:SCRATCH",
  block_id = args.block or os.getenv("REX_BLOCK") or "block:SCRATCH",
}

local function fail(msg) error("FAIL: " .. msg, 0) end
local function expect_equal(got, want, what)
  if got ~= want then fail(what .. ": got " .. tostring(got) .. ", want " .. tostring(want)) end
end

-- Load the plugin with rex.action and rex.bind recorded.
local real_action, real_bind = rex.action, rex.bind
local actions, binds = {}, {}
rex.action = function(spec) actions[spec.name] = spec end
rex.bind = function(key, name) binds[#binds + 1] = { key = key, name = name } end
local plugin = dofile(args.repo .. "/lua/rex-tracks/init.lua")
-- The fixture's file times order the claude and pi rows only.
plugin.setup{ binary = args.binary, agents = { "claude", "pi" } }
rex.action, rex.bind = real_action, real_bind

if not actions.rex_tracks then fail("setup did not define the action rex_tracks") end
if not actions.rex_tracks_recap then fail("setup did not define the action rex_tracks_recap") end
expect_equal(actions.rex_tracks.title, "Tracks: Resume a Session", "action title")
expect_equal(actions.rex_tracks_recap.title, "Tracks: Catch Me Up", "recap action title")
expect_equal(#binds, 0, "keys bound by default")

-- action=recap runs Catch Me Up, which opens a recap pane, not the agent.
local recap = args.action == "recap"
local action = recap and actions.rex_tracks_recap or actions.rex_tracks

-- An option nobody declared is an error.
local ok, err = pcall(plugin.setup, { no_such_option = true })
if ok or not tostring(err):find("unknown option", 1, true) then fail("an unknown option was accepted") end

-- Stubs for the run. The server holds one pane, block:LIVE in
-- session:LIVE; with live=ID it runs that session.
local real_call, real_pick, real_exec = rex.block.call, rex.ui.pick, rex.exec
local real_api, real_queue = rex.call, rex.client.queue
local items, split, focused, selected
rex.call = function(method, params)
  if method == "session.list" then return { sessions = { { session_id = "session:LIVE" } } } end
  if method == "session.attach" then return {} end
  if method == "session.list_blocks" then
    return { blocks = { { block_id = "block:LIVE", window_id = "window:LIVE",
                          creator_name = "com.superlogical.terminal" } } }
  end
  if method == "session.focus_block" then focused = params; return {} end
  fail("unexpected rex.call " .. method)
end
rex.client.queue = function(name, params)
  if name == "session.select" then selected = params; return end
  fail("unexpected rex.client.queue " .. name)
end
rex.block.call = function(creator, method, target)
  if method == "program_resume_records" then
    if target.block_id ~= "block:LIVE" then fail("resume records of " .. tostring(target.block_id)) end
    if not args.live then return { records = {} } end
    return { records = { { program = "claude", command = { "claude", "--resume", args.live },
                           owner = { pid = 4242, name = "claude" } } } }
  end
  if method == "program_status" then return { records = { { state = "working" } } } end
  -- The agent runs in the foreground; with stale=1 it has exited and a
  -- shell has the pane.
  if method == "process" and target.block_id == "block:LIVE" then
    return { foreground = { pid = args.stale and 777 or 4242 } }
  end
  if args.source == "process" then
    -- A pane whose program never reported its folder, such as an agent
    -- started without a shell: pwd is empty, process knows the folder.
    if method == "pwd" then return {} end
    if method == "process" then return { foreground = { cwd = args.cwd } } end
  elseif method == "pwd" then
    return { pwd = "file://localhost" .. args.cwd }
  end
  return real_call(creator, method, target)
end
rex.ui.pick = function(spec)
  items = spec.items
  return spec.items[1].id
end
rex.exec = function(argv, options)
  if argv[1] == args.binary and argv[2] == "open" then
    split = argv
    return { ok = true, stdout = "", stderr = "", code = 0 }
  end
  if argv[1] == args.binary and argv[2] == "list" and args.home then
    local with_home = {}
    for _, a in ipairs(argv) do with_home[#with_home + 1] = a end
    with_home[#with_home + 1] = "--home"
    with_home[#with_home + 1] = args.home
    argv = with_home
  end
  local r, exec_err = real_exec(argv, options)
  if r and argv[2] == "list" and args.warning then r.stderr = args.warning .. "\n" end
  return r, exec_err
end
local real_log, warnings = rex.log, {}
rex.log = function(level, message)
  if level == "warn" then warnings[#warnings + 1] = message end
end
local run_ok, result = pcall(action.run, ctx, {})
rex.block.call, rex.ui.pick, rex.exec = real_call, real_pick, real_exec
rex.call, rex.client.queue, rex.log = real_api, real_queue, real_log
if not run_ok then fail("the action raised: " .. tostring(result)) end

if not items or #items == 0 then fail("the picker got no items") end
expect_equal(table.concat(warnings, "|"), args.warning and "Tracks: " .. args.warning or "", "logged warnings")

-- A session open in a pane comes first, and a pick moves to that pane
-- instead of opening a second copy.
if args.live and not args.stale then
  expect_equal(items[1].id, args.live, "the open session is first")
  if not items[1].subtitle:find("open now", 1, true) then fail("subtitle does not say open now: " .. items[1].subtitle) end
  if not items[1].subtitle:find("working", 1, true) then fail("subtitle has no state: " .. items[1].subtitle) end
  if split then fail("the action opened a second copy") end
  if not focused or focused.block_id ~= "block:LIVE" or focused.session_id ~= "session:LIVE" then
    fail("the action did not focus block:LIVE")
  end
  if not selected or selected.session_id ~= "session:LIVE" or selected.window_id ~= "window:LIVE" then
    fail("the action did not select session:LIVE")
  end
  print("items: " .. #items)
  print("jumped to block:LIVE")
  print("PASS")
  return
end

if focused or selected then fail("the action moved focus with no open session") end
if not split then fail("the action ran no rex-tracks open") end

-- The first item and the argv it leads to.
local first = items[1]
expect_equal(first.icon, "terminal", "icon")
if #first.title > 83 then fail("title longer than 80 characters plus the cut mark") end
if not first.subtitle:find(" ago$") and first.subtitle:sub(-8) ~= "just now" then fail("subtitle has no age: " .. first.subtitle) end

-- open is: rex-tracks open --session S --block B --cwd C --agent A --id ID --split D
expect_equal(split[1], args.binary, "program")
expect_equal(split[2], "open", "argv[2]")
expect_equal(split[3], "--session", "argv[3]")
expect_equal(split[4], ctx.session_id, "session")
expect_equal(split[5], "--block", "argv[5]")
expect_equal(split[6], ctx.block_id, "block")
expect_equal(split[7], "--cwd", "argv[7]")
expect_equal(split[8], args.cwd, "cwd")
expect_equal(split[9], "--agent", "argv[9]")
if split[10] ~= "claude" and split[10] ~= "pi" then fail("unknown agent " .. tostring(split[10])) end
expect_equal(split[11], "--id", "argv[11]")
expect_equal(split[13], "--split", "argv[13]")
expect_equal(split[14], "right", "direction")
if recap then
  expect_equal(split[15], "--recap", "argv[15]")
  expect_equal(#split, 15, "argv length")
else
  expect_equal(#split, 14, "argv length")
end
if split[12]:find("[%s;`$'\"]") then fail("shell character in the id") end

-- Run the same argv for real, with --dry-run, to see the command it builds.
local dry = {}
for i, a in ipairs(split) do dry[i] = a end
dry[#dry + 1] = "--dry-run"
local d = real_exec(dry, { timeout = 10 })
if not d or not d.ok then fail("open --dry-run failed: " .. tostring(d and d.stderr)) end
local tail
if recap then
  tail = '"--keep-open" "--" "' .. args.binary .. '" "recap" "--cwd" "' .. args.cwd ..
         '" "--agent" "' .. split[10] .. '" "--id" "' .. split[12] .. '"'
else
  local resume = { claude = '"claude" "--resume" "', pi = '"pi" "--session" "' }
  tail = resume[split[10]] .. split[12] .. '"'
end
if d.stdout:sub(-#tail - 1) ~= tail .. "\n" then fail("open --dry-run does not end with the pane's command: " .. d.stdout) end

if args.expect == "fixture" then
  expect_equal(first.title, "Explain the build script", "title")
  expect_equal(first.subtitle:sub(1, 3), "pi ", "subtitle starts with the agent")
  expect_equal(split[10] .. " " .. split[12], "pi bbbbbbbb-bbbb-4bbb-8bbb-bbbbbbbbbbbb", "agent and id")
  expect_equal(#items, 5, "item count")
end

-- Print the argv with the ID masked. The ID is the pick, and the last
-- element of a resume argv.
local masked = {}
for i, a in ipairs(split) do masked[i] = (i == 12) and "<ID>" or a end
print("items: " .. #items)
print("subtitle of the first item: " .. first.subtitle)
print("argv: " .. table.concat(masked, " "))
print("PASS")
