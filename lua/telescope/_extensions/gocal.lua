local ok, telescope = pcall(require, "telescope")
if not ok then
  return {}
end

local pickers = require("telescope.pickers")
local finders = require("telescope.finders")
local conf = require("telescope.config").values
local actions = require("telescope.actions")
local action_state = require("telescope.actions.state")
local gocal = require("gocal")
local cli = require("gocal.cli")
local picker = require("gocal.picker")

local function gocal_picker(opts)
  opts = opts or {}
  local cfg = gocal.config
  cli.agenda_json(cfg.bin or "gocal", opts.range or { "today", "+14d" }, function(err, events)
    if err then
      vim.notify("gocal: " .. err, vim.log.levels.ERROR)
      return
    end
    pickers.new(opts, {
      prompt_title = "gocal events",
      finder = finders.new_table({
        results = events,
        entry_maker = function(ev)
          local label = picker.format_event_label(ev)
          return {
            value = ev,
            display = label,
            ordinal = label .. " " .. (ev.description or ""),
          }
        end,
      }),
      sorter = conf.generic_sorter(opts),
      attach_mappings = function(prompt_bufnr)
        actions.select_default:replace(function()
          actions.close(prompt_bufnr)
          local selection = action_state.get_selected_entry()
          if selection and selection.value then
            local ev = selection.value
            gocal.toggle({ view = "day", date = string.sub(ev.start or "", 1, 10) })
          end
        end)
        return true
      end,
    }):find()
  end)
end

return telescope.register_extension({
  exports = {
    gocal = gocal_picker,
  },
})
