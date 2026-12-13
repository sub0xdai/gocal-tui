local M = {}

local state = {
  buf = nil,
  win = nil,
  job = nil,
  style = "float",
  launch_key = "",
  hidden_for_edit = false,
}

local function valid_buf()
  return state.buf ~= nil and vim.api.nvim_buf_is_valid(state.buf)
end

local function valid_win()
  return state.win ~= nil and vim.api.nvim_win_is_valid(state.win)
end

local function float_config(cfg)
  local win_cfg = cfg.window or {}
  local cols = vim.o.columns
  local lines = vim.o.lines - vim.o.cmdheight
  local w = math.max(40, math.floor(cols * (win_cfg.width or 0.85)))
  local h = math.max(12, math.floor(lines * (win_cfg.height or 0.85)))
  return {
    relative = "editor",
    width = w,
    height = h,
    row = math.max(0, math.floor((lines - h) / 2)),
    col = math.max(0, math.floor((cols - w) / 2)),
    style = "minimal",
    border = win_cfg.border or "rounded",
    title = " gocal ",
    title_pos = "center",
  }
end

local function open_window(buf, cfg, style)
  if style == "split" then
    vim.cmd("botright split")
    local win = vim.api.nvim_get_current_win()
    vim.api.nvim_win_set_buf(win, buf)
    return win
  end
  if style == "vsplit" then
    vim.cmd("botright vsplit")
    local win = vim.api.nvim_get_current_win()
    vim.api.nvim_win_set_buf(win, buf)
    return win
  end
  return vim.api.nvim_open_win(buf, true, float_config(cfg))
end

local function build_cmd(cfg, opts)
  local cmd = { cfg.bin or "gocal" }
  if opts.view and opts.view ~= "" then
    cmd[#cmd + 1] = "--view"
    cmd[#cmd + 1] = opts.view
  end
  if opts.date and opts.date ~= "" then
    cmd[#cmd + 1] = "--date"
    cmd[#cmd + 1] = opts.date
  end
  if opts.backlog then
    cmd[#cmd + 1] = "--backlog"
  end
  if cfg.theme and cfg.theme ~= "" then
    cmd[#cmd + 1] = "--theme"
    cmd[#cmd + 1] = cfg.theme
  end
  return cmd
end

local function close_win()
  if valid_win() then
    pcall(vim.api.nvim_win_close, state.win, true)
  end
  state.win = nil
end

function M.open(cfg, opts)
  opts = opts or {}
  local bin = cfg.bin or "gocal"
  if vim.fn.executable(bin) ~= 1 then
    vim.notify("gocal: executable not found: " .. bin, vim.log.levels.ERROR)
    return
  end
  local style = opts.style or (cfg.window and cfg.window.style) or "float"
  local cmd = build_cmd(cfg, opts)
  local key = table.concat(cmd, "\0") .. "|" .. style

  if valid_win() and state.launch_key == key then
    close_win()
    return
  end

  if valid_buf() and state.job ~= nil and state.launch_key == key then
    close_win()
    state.style = style
    state.hidden_for_edit = false
    state.win = open_window(state.buf, cfg, style)
    vim.cmd("startinsert")
    return
  end

  if valid_buf() and state.job ~= nil then
    pcall(vim.fn.jobstop, state.job)
    state.job = nil
  end
  close_win()
  if valid_buf() then
    pcall(vim.api.nvim_buf_delete, state.buf, { force = true })
  end

  local buf = vim.api.nvim_create_buf(false, true)
  vim.bo[buf].bufhidden = "hide"
  vim.bo[buf].filetype = "gocal"
  local win = open_window(buf, cfg, style)
  state.buf = buf
  state.win = win
  state.style = style
  state.launch_key = key
  state.hidden_for_edit = false

  local on_exit = function()
    vim.schedule(function()
      if state.buf ~= buf then
        return
      end
      state.job = nil
      close_win()
      if valid_buf() then
        pcall(vim.api.nvim_buf_delete, state.buf, { force = true })
      end
      state.buf = nil
      state.launch_key = ""
      state.hidden_for_edit = false
    end)
  end
  local job_id
  if vim.fn.has("nvim-0.11") == 1 then
    job_id = vim.fn.jobstart(cmd, { term = true, on_exit = on_exit })
  else
    job_id = vim.fn.termopen(cmd, { on_exit = on_exit })
  end
  if not job_id or job_id <= 0 then
    state.job = nil
    close_win()
    if valid_buf() then
      pcall(vim.api.nvim_buf_delete, state.buf, { force = true })
    end
    state.buf = nil
    state.launch_key = ""
    vim.notify("gocal: failed to start terminal job", vim.log.levels.ERROR)
    return
  end
  state.job = job_id
  vim.cmd("startinsert")
end

function M.hide_for_edit()
  if not valid_win() then
    return false
  end
  close_win()
  state.hidden_for_edit = true
  return true
end

function M.restore_after_edit(cfg)
  if not state.hidden_for_edit or not valid_buf() or state.job == nil then
    state.hidden_for_edit = false
    return
  end
  state.hidden_for_edit = false
  if valid_win() then
    return
  end
  state.win = open_window(state.buf, cfg, state.style)
  vim.cmd("startinsert")
end

function M.resize(cfg)
  if valid_win() and state.style == "float" then
    pcall(vim.api.nvim_win_set_config, state.win, float_config(cfg))
  end
end

return M
