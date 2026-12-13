local cli = require("gocal.cli")

local M = {}

local function format_event_label(ev)
  local day = string.sub(ev.start or "", 1, 10)
  local span = "All day"
  if not ev.all_day then
    local s = string.sub(ev.start or "", 12, 16)
    local e = string.sub(ev["end"] or "", 12, 16)
    span = s .. "-" .. e
  end
  local loc = (ev.location and ev.location ~= "") and (" [" .. ev.location .. "]") or ""
  return string.format("%s  %-11s  %s%s", day, span, ev.summary or "", loc)
end

local function format_markdown_line(ev)
  local span = "All day"
  if not ev.all_day then
    span = string.sub(ev.start or "", 12, 16) .. "-" .. string.sub(ev["end"] or "", 12, 16)
  end
  local loc = (ev.location and ev.location ~= "") and (" (" .. ev.location .. ")") or ""
  return string.format("- %s %s%s", span, ev.summary or "", loc)
end

local function handle_action(gocal, cfg, ev, action)
  local bin = cfg.bin or "gocal"
  if action == "Open in gocal" then
    gocal.toggle({ view = "day", date = string.sub(ev.start or "", 1, 10) })
    return
  end
  if action == "Open link" then
    cli.open_url(bin, ev.id, ev.calendar_id, function(err, url)
      if err or url == "" then
        vim.notify(err or "No meeting or calendar link on event", vim.log.levels.WARN)
        return
      end
      if vim.ui.open then
        vim.ui.open(url)
      else
        vim.notify(url, vim.log.levels.INFO)
      end
    end)
    return
  end
  if action == "Insert Markdown line" then
    if not vim.bo.modifiable then
      vim.notify("gocal: current buffer is not modifiable", vim.log.levels.WARN)
      return
    end
    vim.api.nvim_put({ format_markdown_line(ev) }, "l", true, true)
    return
  end
  if action == "Delete event" then
    cli.delete(bin, ev.id, ev.calendar_id, function(err, out)
      if err then
        vim.notify("gocal: " .. err, vim.log.levels.ERROR)
        return
      end
      vim.notify(out ~= "" and out or "Event deleted", vim.log.levels.INFO)
      gocal.refresh_statusline()
    end)
  end
end

function M.pick(gocal, cfg, range_args)
  local bin = cfg.bin or "gocal"
  local args = (range_args and #range_args > 0) and range_args or { "today", "+14d" }
  cli.agenda_json(bin, args, function(err, events)
    if err then
      vim.notify("gocal: " .. err, vim.log.levels.ERROR)
      return
    end
    if #events == 0 then
      vim.notify("gocal: no events in range", vim.log.levels.INFO)
      return
    end
    vim.ui.select(events, {
      prompt = "gocal events:",
      format_item = format_event_label,
    }, function(choice)
      if not choice then
        return
      end
      local actions = {
        "Open in gocal",
        "Open link",
        "Insert Markdown line",
        "Delete event",
      }
      vim.ui.select(actions, {
        prompt = choice.summary or "Event action:",
      }, function(action)
        if action then
          handle_action(gocal, cfg, choice, action)
        end
      end)
    end)
  end)
end

M.format_event_label = format_event_label
M.format_markdown_line = format_markdown_line

return M
