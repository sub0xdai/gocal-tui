local M = {}

function M.run(bin, args, cb)
  local cmd = { bin }
  for _, a in ipairs(args) do
    cmd[#cmd + 1] = a
  end
  local ok, err = pcall(vim.system, cmd, { text = true }, vim.schedule_wrap(function(obj)
    if obj.code ~= 0 then
      local msg = vim.trim((obj.stderr or "") ~= "" and obj.stderr or (obj.stdout or ""))
      if msg == "" then
        msg = "gocal exited with code " .. tostring(obj.code)
      end
      cb(msg, nil)
      return
    end
    cb(nil, obj.stdout or "")
  end))
  if not ok then
    vim.schedule(function()
      cb(tostring(err), nil)
    end)
  end
end

function M.agenda_json(bin, range_args, cb)
  local args = { "agenda", "--offline", "--format", "json" }
  for _, a in ipairs(range_args or {}) do
    args[#args + 1] = a
  end
  M.run(bin, args, function(err, out)
    if err then
      cb(err, nil)
      return
    end
    local ok, decoded = pcall(vim.json.decode, out)
    if not ok or type(decoded) ~= "table" then
      cb("failed to parse gocal agenda JSON", nil)
      return
    end
    cb(nil, decoded)
  end)
end

function M.agenda_markdown(bin, range_args, cb)
  local args = { "agenda", "--offline", "--format", "markdown" }
  for _, a in ipairs(range_args or {}) do
    args[#args + 1] = a
  end
  M.run(bin, args, function(err, out)
    if err then
      cb(err, nil)
      return
    end
    local lines = vim.split(vim.trim(out), "\n", { plain = true })
    cb(nil, lines)
  end)
end

function M.next_short(bin, cb)
  M.run(bin, { "next", "--short", "--offline" }, function(err, out)
    if err then
      cb(err, "")
      return
    end
    cb(nil, vim.trim(out))
  end)
end

function M.quick(bin, text, cb)
  M.run(bin, { "quick", "--", text }, function(err, out)
    cb(err, vim.trim(out or ""))
  end)
end

function M.backlog_markdown(bin, cb)
  M.run(bin, { "backlog", "--markdown" }, function(err, out)
    if err then
      cb(err, nil)
      return
    end
    cb(nil, vim.split(vim.trim(out), "\n", { plain = true }))
  end)
end

function M.done(bin, id, calendar_id, cb)
  local args = { "done" }
  if calendar_id and calendar_id ~= "" then
    args[#args + 1] = "--calendar"
    args[#args + 1] = calendar_id
  end
  args[#args + 1] = "--"
  args[#args + 1] = id
  M.run(bin, args, function(err, out)
    cb(err, vim.trim(out or ""))
  end)
end

function M.delete(bin, id, calendar_id, cb)
  local args = { "delete" }
  if calendar_id and calendar_id ~= "" then
    args[#args + 1] = "--calendar"
    args[#args + 1] = calendar_id
  end
  args[#args + 1] = "--"
  args[#args + 1] = id
  M.run(bin, args, function(err, out)
    cb(err, vim.trim(out or ""))
  end)
end

function M.open_url(bin, id, calendar_id, cb)
  local args = { "open", "--print" }
  if calendar_id and calendar_id ~= "" then
    args[#args + 1] = "--calendar"
    args[#args + 1] = calendar_id
  end
  args[#args + 1] = "--"
  args[#args + 1] = id
  M.run(bin, args, function(err, out)
    cb(err, vim.trim(out or ""))
  end)
end

return M
