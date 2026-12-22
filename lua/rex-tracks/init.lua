-- rex-tracks: list the recent coding-agent sessions of the focused pane's
-- folder, newest first, and reopen the one you pick in a new split. A
-- session already open in a pane comes first, and a pick moves there.
--
-- The action reads the pane's folder, runs the rex-tracks program to list
-- the sessions, shows them with rex.ui.pick, and on a pick runs
-- `rex-tracks open`, which validates the session ID, builds the resume
-- command, finds rex, and runs `rex split`. This file never looks for rex
-- and never builds a shell string: it passes the program an argv.
local M = {}

local terminal = "com.superlogical.terminal"

-- The protocol this plugin needs from the program: `rex-tracks protocol`
-- prints the one the binary speaks. A binary built before the plugin was
-- updated rejects the flags it does not know, so setup warns.
local protocol = 4

-- Every option, with its default.
local defaults = {
  -- Absolute path of the rex-tracks binary. Empty looks it up on PATH, which on the Rex server is /usr/bin:/bin:/usr/sbin:/sbin on a Mac and holds no rex-tracks.
  binary = "",
  -- Key to bind to Tracks: Resume a Session, or false to bind nothing.
  key = false,
  -- Key to bind to Tracks: Catch Me Up, or false to bind nothing.
  recap_key = false,
  -- Most sessions to list.
  limit = 20,
  -- Where the new pane goes, relative to the focused one: "right", "left", "above", or "below".
  split_direction = "right",
  -- Agents to list, in any order. This build reads "claude", "pi", "codex", "agy", and "opencode".
  agents = { "claude", "pi", "codex", "agy", "opencode" },
}

local split_directions = { right = true, left = true, above = true, below = true }

-- The longest title the picker shows, in characters.
local title_width = 80

-- cut returns s cut to at most width characters, with "..." at the cut.
-- It counts UTF-8 characters, not bytes, so it never splits one.
local function cut(s, width)
  s = s:gsub("%s+", " ")
  local chars, i = 0, 1
  while i <= #s do
    local b = s:byte(i)
    if b < 0x80 or b >= 0xC0 then
      chars = chars + 1
      if chars > width then return s:sub(1, i - 1) .. "..." end
    end
    i = i + 1
  end
  return s
end

-- age says how long ago unix time then was, as "5m ago".
local function age(now, then_)
  local s = now - then_
  if s < 60 then return "just now" end
  if s < 3600 then return string.format("%dm ago", math.floor(s / 60)) end
  if s < 86400 then return string.format("%dh ago", math.floor(s / 3600)) end
  if s < 30 * 86400 then return string.format("%dd ago", math.floor(s / 86400)) end
  return string.format("%dmo ago", math.floor(s / (30 * 86400)))
end

-- live_panes finds the panes that run one of the sessions in rows, a map
-- of session ID to list row, across every session on this server. A pane
-- runs a session when one of its resume records is for the row's agent,
-- has the ID as a whole argument, as in `claude --resume ID`, and belongs
-- to the pane's foreground process; the last test drops a record left
-- behind by an agent that has exited. It returns, per ID, the first such
-- pane: { session_id, window_id, block_id, state }, state being the
-- program's reported status, such as "working", or nil.
local function live_panes(ctx, rows)
  local found = {}
  local list = rex.call("session.list", {})
  for _, s in ipairs(list and list.sessions or {}) do
    -- an action can read only the session it is attached to
    rex.call("session.attach", { session_id = s.session_id })
    local blocks = rex.call("session.list_blocks", { session_id = s.session_id })
    for _, b in ipairs(blocks and blocks.blocks or {}) do
      if b.window_id and b.creator_name == terminal then
        local target = { session_id = s.session_id, block_id = b.block_id }
        local r = rex.block.call(terminal, "program_resume_records", target)
        for _, rec in ipairs(r and r.records or {}) do
          for _, arg in ipairs(rec.command or {}) do
            local row = rows[arg]
            if row and not found[arg] and rec.program == row.agent and rec.owner then
              local p = rex.block.call(terminal, "process", target)
              if p and p.foreground and p.foreground.pid == rec.owner.pid then
                local st = rex.block.call(terminal, "program_status", target)
                found[arg] = { session_id = s.session_id, window_id = b.window_id, block_id = b.block_id,
                               state = st and st.records and st.records[1] and st.records[1].state }
              end
            end
          end
        end
      end
    end
  end
  rex.call("session.attach", { session_id = ctx.session_id })
  return found
end

local function binary(opts)
  return opts.binary ~= "" and opts.binary or "rex-tracks"
end

function M.setup(user)
  local opts = {}
  for k, v in pairs(defaults) do opts[k] = v end
  for k, v in pairs(user or {}) do
    if defaults[k] == nil then error("rex-tracks: unknown option " .. tostring(k), 0) end
    opts[k] = v
  end
  if not split_directions[opts.split_direction] then
    error("rex-tracks: split_direction must be \"right\", \"left\", \"above\", or \"below\"", 0)
  end
  if type(opts.limit) ~= "number" or opts.limit < 1 or opts.limit ~= math.floor(opts.limit) then
    error("rex-tracks: limit must be a whole number of at least 1", 0)
  end
  if type(opts.agents) ~= "table" or #opts.agents == 0 then
    error("rex-tracks: agents must be a list of at least one name", 0)
  end
  -- A binary older than the plugin fails on flags it does not know, with
  -- no hint why. Say it once, when the config loads. Without an absolute
  -- binary the PATH here may not be the one the runs see, so nothing is
  -- checked.
  if opts.binary ~= "" then
    local ok, r = pcall(rex.exec, { opts.binary, "protocol" }, { timeout = 2 })
    local have = ok and r and r.ok and tonumber((r.stdout or ""):match("%d+"))
    if not have or have < protocol then
      rex.log("warn", string.format("Tracks: %s speaks protocol %s and the plugin needs %d; build it again",
        opts.binary, have and tostring(have) or "none", protocol))
    end
  end

  -- choose lists the sessions of agents in the focused pane's folder and
  -- shows them in a picker titled title. It returns the picked row and the
  -- open panes (see live_panes), or nil and the action's result when
  -- nothing was picked.
  local function choose(ctx, title, agents)
    if not ctx.block_id then error("Tracks: no focused pane", 0) end
    local target = { session_id = ctx.session_id, block_id = ctx.block_id }
    -- pwd holds only what the pane's program reported, so it is empty in
    -- a pane that runs an agent without a shell. process reads the folder
    -- of the program itself.
    local cwd
    local pwd, err = rex.block.call(terminal, "pwd", target)
    if pwd and pwd.pwd and pwd.pwd ~= "" then
      cwd = pwd.pwd
    else
      local p
      p, err = rex.block.call(terminal, "process", target)
      cwd = p and ((p.foreground and p.foreground.cwd) or (p.child and p.child.cwd))
    end
    if not cwd or cwd == "" then
      error("Tracks: the pane has no folder: " .. tostring(err), 0)
    end

    local r
    r, err = rex.exec({ binary(opts), "list", "--cwd", cwd, "--limit", tostring(opts.limit),
                        "--agents", table.concat(agents, ",") }, { timeout = 10 })
    if not r then error("Tracks: " .. tostring(err), 0) end
    if not r.ok then
      error("Tracks: " .. (r.stderr ~= "" and r.stderr or ("exit " .. tostring(r.code))), 0)
    end
    -- An agent whose sessions cannot be read is only a warning on stderr.
    if r.stderr ~= "" then rex.log("warn", "Tracks: " .. r.stderr:gsub("%s+$", "")) end
    local rows = rex.json.decode(r.stdout)
    if #rows == 0 then
      rex.log("info", "Tracks: no sessions for " .. cwd)
      return nil, { sessions = 0 }
    end

    -- Sessions open in a pane come first. On a Rex host the calls would
    -- reach the host's sessions, which the app cannot select by ID.
    local by_id = {}
    for _, row in ipairs(rows) do by_id[row.id] = row end
    local live = ctx.server and {} or live_panes(ctx, by_id)
    local ordered = {}
    for _, row in ipairs(rows) do
      if live[row.id] then ordered[#ordered + 1] = row end
    end
    for _, row in ipairs(rows) do
      if not live[row.id] then ordered[#ordered + 1] = row end
    end

    local now = os.time()
    local items = {}
    for _, row in ipairs(ordered) do
      local subtitle = row.agent .. " \194\183 " .. age(now, row.updated_unix)
      local pane = live[row.id]
      if pane then
        subtitle = row.agent .. " \194\183 open now" .. (pane.state and (" \194\183 " .. pane.state) or "")
      end
      items[#items + 1] = {
        id = row.id,
        title = cut(row.title, title_width),
        subtitle = subtitle,
        icon = "terminal",
      }
    end
    local pick
    pick, err = rex.ui.pick{ title = title, items = items }
    -- A list closed without a pick is no error; an app that cannot show
    -- one is.
    if not pick then
      if err == nil or err == "cancelled" or err == "timeout" then return nil, { sessions = #rows } end
      error("Tracks: no app showed the list: " .. tostring(err), 0)
    end
    local row = by_id[pick]
    if not row then error("Tracks: unknown pick", 0) end
    return row, live
  end

  -- open runs `rex-tracks open` for row with the extra flags. An argv,
  -- never a shell string: the program checks the ID, builds the pane's
  -- command, and runs rex split.
  local function open(ctx, row, extra)
    local argv = { binary(opts), "open", "--session", ctx.session_id, "--block", ctx.block_id,
                   "--cwd", row.cwd, "--agent", row.agent, "--id", row.id,
                   "--split", opts.split_direction }
    for _, a in ipairs(extra) do argv[#argv + 1] = a end
    local s, err = rex.exec(argv, { timeout = 10 })
    if not s then error("Tracks: " .. tostring(err), 0) end
    if not s.ok then
      error("Tracks: " .. (s.stderr ~= "" and s.stderr or ("exit " .. tostring(s.code))), 0)
    end
  end

  rex.action{
    name = "rex_tracks",
    title = "Tracks: Resume a Session",
    keywords = "resume session agent claude pi codex agy opencode history",
    run = function(ctx)
      local row, live = choose(ctx, "Tracks: Resume a Session", opts.agents)
      if not row then return live end

      -- A second copy of an open session would write to the same file, so
      -- move to the pane that has it.
      local pane = live[row.id]
      if pane then
        rex.call("session.attach", { session_id = pane.session_id })
        rex.call("session.focus_block", { session_id = pane.session_id, block_id = pane.block_id })
        rex.call("session.attach", { session_id = ctx.session_id })
        rex.client.queue("session.select", { session_id = pane.session_id, window_id = pane.window_id })
        return { focused = pane.block_id }
      end
      open(ctx, row, {})
      return { resumed = row.id, agent = row.agent }
    end,
  }

  rex.action{
    name = "rex_tracks_recap",
    title = "Tracks: Catch Me Up",
    keywords = "recap summary session agent claude pi history",
    run = function(ctx)
      -- The program can recap only claude and pi sessions.
      local agents = {}
      for _, a in ipairs(opts.agents) do
        if a == "claude" or a == "pi" then agents[#agents + 1] = a end
      end
      if #agents == 0 then error("Tracks: Catch Me Up reads only claude and pi sessions", 0) end
      local row, live = choose(ctx, "Tracks: Catch Me Up", agents)
      if not row then return live end
      open(ctx, row, { "--recap" })
      return { recapped = row.id, agent = row.agent }
    end,
  }

  if opts.key then
    rex.bind(opts.key, "rex_tracks")
  end
  if opts.recap_key then
    rex.bind(opts.recap_key, "rex_tracks_recap")
  end
end

return M
