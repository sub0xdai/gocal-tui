local cli = require("gocal.cli")
local terminal = require("gocal.terminal")
local statusline = require("gocal.statusline")
local picker = require("gocal.picker")

local M = {}

local defaults = {
  bin = "gocal",
  theme = "",
  edit_cmd = "tabedit",
  auto_date_from_buf = true,
  window = {
    style = "float",
    width = 0.85,
    height = 0.85,
    border = "rounded",
  },
  statusline = {
    enabled = true,
    interval_ms = 30000,
  },
  keymaps = false,
}

M.config = vim.deepcopy(defaults)

local function apply_keymaps(km)
  if km == true then
    km = {
      toggle = "<leader>cc",
      quick = "<leader>cq",
      agenda = "<leader>ca",
      pick = "<leader>cp",
      block = "<leader>cb",
    }
  end
  if type(km) ~= "table" then
    return
  end
  if km.toggle then
    vim.keymap.set("n", km.toggle, "<cmd>Gocal<cr>", { desc = "Toggle gocal" })
  end
  if km.quick then
    vim.keymap.set("n", km.quick, "<cmd>GocalQuick<cr>", { desc = "gocal quick-add" })
  end
  if km.agenda then
    vim.keymap.set("n", km.agenda, "<cmd>GocalAgenda<cr>", { desc = "Insert gocal agenda" })
  end
  if km.pick then
    vim.keymap.set("n", km.pick, "<cmd>GocalPick<cr>", { desc = "Pick gocal event" })
  end
  if km.block then
    vim.keymap.set({ "n", "v" }, km.block, ":GocalBlock<cr>", { desc = "Time-block in gocal" })
  end
end

function M.setup(opts)
  M.config = vim.tbl_deep_extend("force", vim.deepcopy(defaults), opts or {})
  local group = vim.api.nvim_create_augroup("GocalNvim", { clear = true })
  vim.api.nvim_create_autocmd("VimResized", {
    group = group,
    callback = function()
      terminal.resize(M.config)
    end,
  })
  statusline.start(M.config)
  apply_keymaps(M.config.keymaps)
end

function M.detect_buf_date()
  if not M.config.auto_date_from_buf then
    return ""
  end
  local name = vim.api.nvim_buf_get_name(0)
  return string.match(name or "", "(%d%d%d%d%-%d%d%-%d%d)") or ""
end

function M.toggle(opts)
  opts = vim.deepcopy(opts or {})
  if (not opts.date or opts.date == "") then
    local detected = M.detect_buf_date()
    if detected ~= "" then
      opts.date = detected
    end
  end
  terminal.open(M.config, opts)
end

function M.open_split(opts)
  opts = vim.deepcopy(opts or {})
  opts.style = opts.style or "split"
  M.toggle(opts)
end

function M.quick(text)
  local function submit(input)
    local trimmed = vim.trim(input or "")
    if trimmed == "" then
      return
    end
    cli.quick(M.config.bin, trimmed, function(err, out)
      if err then
        vim.notify("gocal: " .. err, vim.log.levels.ERROR)
        return
      end
      vim.notify(out ~= "" and out or "Event created", vim.log.levels.INFO)
      statusline.refresh(M.config)
    end)
  end
  if text and vim.trim(text) ~= "" then
    submit(text)
    return
  end
  vim.ui.input({ prompt = "gocal quick: " }, submit)
end

function M.insert_agenda(range_args)
  local target_buf = vim.api.nvim_get_current_buf()
  local row = vim.api.nvim_win_get_cursor(0)[1]
  cli.agenda_markdown(M.config.bin, range_args, function(err, lines)
    if err then
      vim.notify("gocal: " .. err, vim.log.levels.ERROR)
      return
    end
    if not vim.api.nvim_buf_is_valid(target_buf) or not vim.bo[target_buf].modifiable then
      vim.notify("gocal: target buffer is not modifiable", vim.log.levels.WARN)
      return
    end
    local line_count = vim.api.nvim_buf_line_count(target_buf)
    local insert_at = math.min(row, line_count)
    vim.api.nvim_buf_set_lines(target_buf, insert_at, insert_at, false, lines)
  end)
end

function M.next_event()
  cli.next_short(M.config.bin, function(err, text)
    if err then
      vim.notify("gocal: " .. err, vim.log.levels.ERROR)
      return
    end
    local msg = text ~= "" and ("gocal: " .. text) or "gocal: no upcoming events"
    vim.notify(msg, vim.log.levels.INFO)
  end)
end

function M.insert_backlog()
  local target_buf = vim.api.nvim_get_current_buf()
  local row = vim.api.nvim_win_get_cursor(0)[1]
  cli.backlog_markdown(M.config.bin, function(err, lines)
    if err then
      vim.notify("gocal: " .. err, vim.log.levels.ERROR)
      return
    end
    if not vim.api.nvim_buf_is_valid(target_buf) or not vim.bo[target_buf].modifiable then
      vim.notify("gocal: target buffer is not modifiable", vim.log.levels.WARN)
      return
    end
    local line_count = vim.api.nvim_buf_line_count(target_buf)
    local insert_at = math.min(row, line_count)
    vim.api.nvim_buf_set_lines(target_buf, insert_at, insert_at, false, lines)
  end)
end

function M.block_selection(line1, line2)
  local lines = vim.api.nvim_buf_get_lines(0, math.max(0, line1 - 1), line2, false)
  local text = vim.trim(table.concat(lines, " "))
  text = string.gsub(text, "^[%-%*%+]%s*%[[ xX]%]%s*", "")
  text = string.gsub(text, "^[%-%*%+]%s+", "")
  local seed = text
  local date = M.detect_buf_date()
  if date ~= "" then
    seed = seed .. " " .. date .. " "
  else
    seed = seed .. " "
  end
  vim.ui.input({ prompt = "gocal block: ", default = seed }, function(input)
    if input and vim.trim(input) ~= "" then
      M.quick(input)
    end
  end)
end

function M.pick(range_args)
  picker.pick(M, M.config, range_args)
end

function M.statusline()
  return statusline.get()
end

function M.lualine()
  return statusline.lualine()
end

function M.refresh_statusline()
  statusline.refresh(M.config)
end

function M._open_edit(spec)
  if type(spec) ~= "table" or not spec.path or spec.path == "" then
    return
  end
  local was_open = terminal.hide_for_edit()
  vim.cmd("stopinsert")
  local edit_cmd = M.config.edit_cmd or "tabedit"
  vim.cmd(edit_cmd .. " " .. vim.fn.fnameescape(spec.path))
  local edit_win = vim.api.nvim_get_current_win()
  local buf = vim.api.nvim_get_current_buf()
  if type(spec.line) == "number" and spec.line > 0 then
    pcall(vim.api.nvim_win_set_cursor, edit_win, { spec.line, 0 })
  end
  if spec.kind == "event" then
    vim.bo[buf].bufhidden = "wipe"
  end
  local grp = vim.api.nvim_create_augroup("GocalEdit_" .. buf .. "_" .. edit_win, { clear = true })
  local finished = false
  local function finish()
    if finished then
      return
    end
    finished = true
    pcall(vim.api.nvim_del_augroup_by_id, grp)
    if spec.done and spec.done ~= "" then
      local f = io.open(spec.done, "w")
      if f then
        f:write("done\n")
        f:close()
      end
    end
    statusline.refresh(M.config)
    if was_open then
      vim.schedule(function()
        terminal.restore_after_edit(M.config)
      end)
    end
  end
  vim.api.nvim_create_autocmd("BufWipeout", {
    group = grp,
    buffer = buf,
    once = true,
    callback = finish,
  })
  vim.api.nvim_create_autocmd("WinClosed", {
    group = grp,
    pattern = tostring(edit_win),
    once = true,
    callback = finish,
  })
  vim.api.nvim_create_autocmd("VimLeavePre", {
    group = grp,
    once = true,
    callback = finish,
  })
end

return M
