-- Scratch test of lua/rex-tracks/init.lua, run by `rex do`. It touches no
-- config and does not reload one. It loads the plugin, calls setup with the
-- built binary, and runs the rex_tracks action with three stubs:
--
--   rex.block.call "pwd"  returns the folder in cwd=, as a file:// URL;
--                         with source=process it returns {} and "process"
--                         returns the folder as foreground.cwd
--   rex.ui.pick           records the items and picks the first one
--   rex.exec "open"       records the rex-tracks open argv and runs nothing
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
plugin.setup{ binary = args.binary }
rex.action, rex.bind = real_action, real_bind

local action = actions.rex_tracks
if not action then fail("setup did not define the action rex_tracks") end
expect_equal(action.title, "Tracks: Resume a Session", "action title")
expect_equal(#binds, 0, "keys bound by default")

-- An option nobody declared is an error.
local ok, err = pcall(plugin.setup, { no_such_option = true })
if ok or not tostring(err):find("unknown option", 1, true) then fail("an unknown option was accepted") end

-- Stubs for the run.
local real_call, real_pick, real_exec = rex.block.call, rex.ui.pick, rex.exec
local items, split
rex.block.call = function(creator, method, target)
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
  return real_exec(argv, options)
end
local run_ok, result = pcall(action.run, ctx, {})
rex.block.call, rex.ui.pick, rex.exec = real_call, real_pick, real_exec
if not run_ok then fail("the action raised: " .. tostring(result)) end

if not items or #items == 0 then fail("the picker got no items") end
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
expect_equal(#split, 14, "argv length")
if split[12]:find("[%s;`$'\"]") then fail("shell character in the id") end

-- Run the same argv for real, with --dry-run, to see the command it builds.
local dry = {}
for i, a in ipairs(split) do dry[i] = a end
dry[#dry + 1] = "--dry-run"
local d = real_exec(dry, { timeout = 10 })
if not d or not d.ok then fail("open --dry-run failed: " .. tostring(d and d.stderr)) end
local resume = { claude = '"claude" "--resume" "', pi = '"pi" "--session" "' }
local tail = resume[split[10]] .. split[12] .. '"'
if d.stdout:sub(-#tail - 1) ~= tail .. "\n" then fail("open --dry-run does not end with the resume command") end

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
