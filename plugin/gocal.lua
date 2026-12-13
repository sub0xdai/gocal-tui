if vim.g.loaded_gocal == 1 then
  return
end
vim.g.loaded_gocal = 1

local function gocal()
  return require("gocal")
end

vim.api.nvim_create_user_command("Gocal", function(opts)
  local view = opts.fargs[1] or ""
  local date = opts.fargs[2] or ""
  gocal().toggle({ view = view, date = date })
end, {
  nargs = "*",
  complete = function()
    return { "day", "week", "month" }
  end,
  desc = "Toggle gocal TUI window",
})

vim.api.nvim_create_user_command("GocalSplit", function(opts)
  local view = opts.fargs[1] or ""
  local date = opts.fargs[2] or ""
  gocal().open_split({ view = view, date = date, style = "split" })
end, {
  nargs = "*",
  complete = function()
    return { "day", "week", "month" }
  end,
  desc = "Open gocal in a horizontal split",
})

vim.api.nvim_create_user_command("GocalQuick", function(opts)
  gocal().quick(opts.args)
end, {
  nargs = "*",
  desc = "Quick-add a calendar event in plain English",
})

vim.api.nvim_create_user_command("GocalAgenda", function(opts)
  gocal().insert_agenda(opts.fargs)
end, {
  nargs = "*",
  desc = "Insert Markdown agenda into the current buffer",
})

vim.api.nvim_create_user_command("GocalNext", function()
  gocal().next_event()
end, {
  nargs = 0,
  desc = "Show current or next upcoming event",
})

vim.api.nvim_create_user_command("GocalBacklog", function()
  gocal().insert_backlog()
end, {
  nargs = 0,
  desc = "Insert unscheduled backlog checklist into current buffer",
})

vim.api.nvim_create_user_command("GocalPick", function(opts)
  gocal().pick(opts.fargs)
end, {
  nargs = "*",
  desc = "Pick an upcoming calendar event",
})

vim.api.nvim_create_user_command("GocalBlock", function(opts)
  gocal().block_selection(opts.line1, opts.line2)
end, {
  range = true,
  desc = "Time-block current line or visual selection in gocal",
})
