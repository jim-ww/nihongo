local mp = require 'mp'
local utils = require 'mp.utils'
local options = require 'mp.options'

local opts = {
    binary = "nihongo",
    results = 8,
    senses = 4,
    font_size = 30,
    font = "Noto Sans CJK JP",
}
options.read_options(opts, "nihongo")

local EXIT_NO_DICT = 2

local state = nil
local downloading = false
local no_dict = false
local overlay = mp.create_osd_overlay("ass-events")

local function split_chars(s)
    local chars = {}
    for c in s:gmatch("[%z\1-\127\194-\244][\128-\191]*") do
        chars[#chars + 1] = c == "\n" and " " or c
    end
    return chars
end

local function ass_escape(s)
    return (s:gsub("\\", "\\\239\187\191"):gsub("{", "\\{"):gsub("}", "\\}"):gsub("\n", "\\N"))
end

local function lookup(pos)
    if state.cache[pos] then
        return state.cache[pos]
    end
    local text = table.concat(state.chars, "", pos)
    local res = mp.command_native({
        name = "subprocess",
        args = { opts.binary, "-scan", "-json", "-l", tostring(opts.results), text },
        capture_stdout = true,
        capture_stderr = true,
        playback_only = false,
    })
    local results = {}
    if res.status == 0 then
        results = utils.parse_json(res.stdout) or {}
    elseif res.status == EXIT_NO_DICT then
        no_dict = true
        return results
    else
        mp.msg.error("nihongo failed: " .. (res.stderr or res.error_string or ""))
    end
    state.cache[pos] = results
    return results
end

local function senses_of(entry)
    local lines = {}
    local n = 0
    if entry.groups and #entry.groups > 0 then
        for _, g in ipairs(entry.groups) do
            if g.pos and #g.pos > 0 then
                lines[#lines + 1] = "{\\i1\\1c&HAAAAAA&}" .. ass_escape(table.concat(g.pos, ", ")) .. "{\\i0\\1c&HFFFFFF&}"
            end
            for _, s in ipairs(g.senses or {}) do
                n = n + 1
                lines[#lines + 1] = n .. ". " .. ass_escape(s.gloss)
            end
        end
    else
        for _, d in ipairs(entry.definitions or {}) do
            n = n + 1
            lines[#lines + 1] = n .. ". " .. ass_escape(d)
        end
    end
    return lines, n
end

local function render()
    local w, h = mp.get_osd_size()
    if not w or h == 0 then
        w, h = 1280, 720
    end
    overlay.res_y = 720
    overlay.res_x = math.floor(720 * w / h)

    local results = lookup(state.pos)
    local r = results[state.index]
    local len = r and r.length or 1

    local function part(i, j)
        return ass_escape(table.concat(state.chars, "", i, math.min(j, #state.chars)))
    end
    local line = {
        part(1, state.pos - 1),
        r and "{\\1c&H00D7FF&}" or "{\\1c&H8080FF&}",
        part(state.pos, state.pos + len - 1),
        "{\\1c&HFFFFFF&}",
        part(state.pos + len, #state.chars),
    }

    local style = ("{\\fn%s\\fs%d\\bord2\\shad0\\3c&H000000&\\1c&HFFFFFF&}"):format(opts.font, opts.font_size)
    local events = { ("{\\an8\\pos(%d,20)}%s%s"):format(overlay.res_x / 2, style, table.concat(line)) }

    local popup = {}
    if r then
        local e = r.entry
        local head = "{\\b1}" .. ass_escape(e.expression) .. "{\\b0}"
        if e.reading ~= "" and e.reading ~= e.expression then
            head = head .. "  " .. ass_escape(e.reading)
        end
        if #results > 1 then
            head = head .. ("  {\\1c&HAAAAAA&}%d/%d{\\1c&HFFFFFF&}"):format(state.index, #results)
        end
        popup[#popup + 1] = head
        if r.reasons and #r.reasons > 0 then
            popup[#popup + 1] = "{\\1c&HAAAAAA&}← " .. ass_escape(table.concat(r.reasons, " → ")) .. "{\\1c&HFFFFFF&}"
        end
        local lines, n = senses_of(e)
        local shown, count = {}, 0
        for _, l in ipairs(lines) do
            if l:match("^%d+%. ") then
                count = count + 1
                if not state.full and count > opts.senses then
                    break
                end
            end
            shown[#shown + 1] = l
        end
        for _, l in ipairs(shown) do
            popup[#popup + 1] = l
        end
        if not state.full and n > opts.senses then
            popup[#popup + 1] = ("{\\1c&HAAAAAA&}… %d more (Enter){\\1c&HFFFFFF&}"):format(n - opts.senses)
        end
    else
        local msg = "no match"
        if downloading then
            msg = "downloading dictionary…"
        elseif no_dict then
            msg = "no dictionary installed, press D to download Jitendex"
        end
        popup[#popup + 1] = "{\\1c&HAAAAAA&}" .. msg .. "{\\1c&HFFFFFF&}"
    end
    local pstyle = ("{\\fn%s\\fs%d\\bord3\\shad0\\3c&H202020&\\1c&HFFFFFF&}"):format(opts.font, math.floor(opts.font_size * 0.7))
    events[#events + 1] = ("{\\an7\\pos(30,%d)}%s%s"):format(
        opts.font_size + 50, pstyle, table.concat(popup, "\\N"))

    overlay.data = table.concat(events, "\n")
    overlay:update()
end

local function move(delta)
    local pos = state.pos + delta
    if pos < 1 or pos > #state.chars then
        return
    end
    state.pos, state.index, state.full = pos, 1, false
    render()
end

local function jump(dir)
    local r = lookup(state.pos)[state.index]
    if dir > 0 and r then
        move(r.length)
    else
        move(dir)
    end
end

local function cycle(delta)
    local n = #lookup(state.pos)
    if n == 0 then
        return
    end
    state.index = (state.index - 1 + delta) % n + 1
    state.full = false
    render()
end

local stop

local function download()
    if downloading or not no_dict then
        return
    end
    downloading = true
    if state then render() end
    mp.command_native_async({
        name = "subprocess",
        args = { opts.binary, "-download" },
        capture_stdout = true,
        capture_stderr = true,
        playback_only = false,
    }, function(_, res)
        downloading = false
        if res and res.status == 0 then
            no_dict = false
            mp.osd_message("nihongo: dictionary installed", 3)
        else
            mp.msg.error("nihongo -download failed: " .. ((res and res.stderr) or ""))
            mp.osd_message("nihongo: dictionary download failed, see console", 5)
        end
        if state then
            state.cache = {}
            render()
        end
    end)
end

local bindings = {
    { "LEFT", function() move(-1) end },
    { "h", function() move(-1) end },
    { "RIGHT", function() move(1) end },
    { "l", function() move(1) end },
    { "w", function() jump(1) end },
    { "b", function() jump(-1) end },
    { "DOWN", function() cycle(1) end },
    { "j", function() cycle(1) end },
    { "UP", function() cycle(-1) end },
    { "k", function() cycle(-1) end },
    { "ENTER", function() state.full = not state.full; render() end },
    { "D", download },
    { "ESC", function() stop() end },
    { "d", function() stop() end },
}

stop = function()
    if not state then
        return
    end
    for i in ipairs(bindings) do
        mp.remove_key_binding("nihongo-" .. i)
    end
    overlay:remove()
    mp.set_property_native("sub-visibility", state.sub_visibility)
    mp.set_property_native("pause", state.paused)
    state = nil
end

local function start()
    local text = mp.get_property("sub-text", "")
    if text == "" then
        mp.osd_message("no subtitle")
        return
    end
    state = {
        chars = split_chars(text),
        pos = 1,
        index = 1,
        cache = {},
        full = false,
        paused = mp.get_property_native("pause"),
        sub_visibility = mp.get_property_native("sub-visibility"),
    }
    while state.pos < #state.chars and state.chars[state.pos]:match("^%s$") do
        state.pos = state.pos + 1
    end
    mp.set_property_native("pause", true)
    mp.set_property_native("sub-visibility", false)
    for i, b in ipairs(bindings) do
        mp.add_forced_key_binding(b[1], "nihongo-" .. i, b[2], { repeatable = true })
    end
    render()
end

mp.add_key_binding(nil, "lookup", function()
    if state then stop() else start() end
end)
mp.observe_property("osd-dimensions", "native", function()
    if state then render() end
end)
