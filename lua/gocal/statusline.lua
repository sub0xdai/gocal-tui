local cli = require("gocal.cli")

local M = {}

local uv = vim.uv or vim.loop
local cached = ""
local timer = nil

function M.refresh(cfg)
  local bin = (cfg and cfg.bin) or "gocal"
  cli.next_short(bin, function(err, text)
    if not err then
      cached = text or ""
    end
  end)
end

function M.start(cfg)
  M.stop()
  local sl = (cfg and cfg.statusline) or {}
  if sl.enabled == false then
    return
  end
  local interval = sl.interval_ms or 30000
  M.refresh(cfg)
  timer = uv.new_timer()
  if not timer then
    return
  end
  timer:start(interval, interval, vim.schedule_wrap(function()
    M.refresh(cfg)
  end))
end

function M.stop()
  if timer then
    pcall(function()
      timer:stop()
      timer:close()
    end)
    timer = nil
  end
end

function M.get()
  return cached
end

function M.lualine()
  return {
    function()
      return cached
    end,
    cond = function()
      return cached ~= ""
    end,
  }
end

return M
