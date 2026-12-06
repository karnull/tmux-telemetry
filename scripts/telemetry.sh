#!/usr/bin/env bash

# Logs which herdr workspace and git branch (or folder) has focus, to a CSV file
# for the week that is rolled into one for its year each Monday; timesheet turns
# the records into a report

ACTION=$1
shift

LOGS="${TELEMETRY_DIR:-${XDG_STATE_HOME:-$HOME/.local/state}/telemetry}"
HEADER="timestamp,event,session,context"
LABELS="Bench Research Hardware"
SELF="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)/$(basename "${BASH_SOURCE[0]}")"
API="$(dirname "$SELF")/api.zsh"
PLUGIN=${HERDR_PLUGIN_ID:-telemetry}
CONFIG="${HERDR_PLUGIN_CONFIG_DIR:-${XDG_CONFIG_HOME:-$HOME/.config}/herdr/plugins/config/$PLUGIN}/config.toml"

# how often the watcher looks, in seconds, and how long a gap between two looks
# must be to mean the machine slept; the tests make both shorter
TICK=${TELEMETRY_TICK:-5}
GAP=${TELEMETRY_GAP:-120}


show_help() {
cat <<'EOF'
Usage: telemetry [action]

Actions:
  record [PANE]   log the workspace, and the pane's or tab's name or else the
                  branch or folder; the pane in focus without one
  event           run by herdr when focus moves or something is renamed
  start           run by herdr when it starts: start the watcher
  watch           keep watch while herdr runs: a gap from a restart goes down as
                  AFK, detaching is away, and the day ends when herdr or the
                  machine stops
  resume <FROM> <TO>
                  log a gap between two moments, as seconds since 1970
  ask [SINCE] [SESSION]
                  in a popup, ask whether anyone is there after a quiet spell,
                  and once they are back, where they were
  answer <SINCE> <SESSION> <ANSWER>
                  log where the time since a quiet spell began went
  meeting         start or end a project meeting in the workspace in focus
  external        start or end an external meeting, which marks every workspace;
                  ending one asks what it was about
  topic [SINCE]   in a popup, ask what the external meeting begun then was about
  break <afk|lunch>
                  log a break, and cover the screen until a key is pressed
  overlay [afk|lunch]
                  runs in the break's popup: show it, and end it on any key
  roll            add the weeks before this one to their year files, with repeated
                  records folded together; the first record of a week does this

Notes:
  - herdr and the shell hook run record, event and start, not by hand
  - popups take their arguments from TELEMETRY_SINCE, TELEMETRY_SESSION and
    TELEMETRY_BREAK when run by herdr
  - timesheet reads the records and reports the time spent
EOF
}

# <name>: a setting from the plugin's config.toml, written as name = value
option() {
    local key value
    [[ -r "$CONFIG" ]] || return 0
    while IFS='=' read -r key value; do
        key=${key//[[:space:]]/}
        [[ "$key" == "$1" ]] || continue
        value=${value#"${value%%[![:space:]]*}"}
        value=${value%"${value##*[![:space:]]}"}
        [[ "$value" == \"*\" ]] && value=${value:1:-1}
        echo "$value"
        return
    done < "$CONFIG"
}


#-------------------------------------------------------------------------------
# herdr

# <request>...: each request on herdr's socket, and each response on a line
api() {
    zsh -f "$API" "$@" 2>/dev/null
}

# <method> [params]: a request as herdr's API takes it
request() {
    printf '{"id":"telemetry","method":"%s","params":%s}' "$1" "${2:-"{}"}"
}

# <text>: as a JSON string
quote() {
    local s=$1
    s=${s//\\/\\\\}
    s=${s//\"/\\\"}
    s=${s//$'\n'/\\n}
    s=${s//$'\r'/\\r}
    s=${s//$'\t'/\\t}
    printf '"%s"' "$s"
}

# <json>: every value in it as its path, a tab and the value as JSON writes it,
# one a line, with paths such as result.workspaces.0.label
json_flat() {
    local rest=$1 token depth=0 want_key=0 path i
    local kind=() key=()
    local re='^[[:space:]]*("([^"\\]|\\.)*"|[][{}:,]|[^][{}:,"[:space:]]+)'
    while [[ $rest =~ $re ]]; do
        token=${BASH_REMATCH[1]}
        rest=${rest:${#BASH_REMATCH[0]}}
        case "$token" in
            "{"|"[")
                (( depth++ ))
                kind[depth]=$token
                key[depth]=0
                [[ "$token" == "{" ]] && want_key=1
                ;;
            "}"|"]")
                (( depth-- ))
                ;;
            ",")
                if [[ "${kind[depth]}" == "[" ]]; then
                    (( key[depth]++ ))
                else
                    want_key=1
                fi
                ;;
            ":")
                ;;
            *)
                if (( want_key )); then
                    # herdr's keys are plain names, so their quotes are all there is to strip
                    key[depth]=${token:1:-1}
                    want_key=0
                    continue
                fi
                path=${key[1]}
                for (( i = 2; i <= depth; i++ )); do
                    path+=".${key[i]}"
                done
                printf '%s\t%s\n' "$path" "$token"
                ;;
        esac
    done
}

# <value>: a JSON value as plain text; a string loses its quotes and escapes
json_text() {
    local s=$1
    [[ "$s" == \"*\" ]] || { [[ "$s" != null ]] && printf '%s' "$s"; return; }
    s=${s:1:-1}
    s=${s//\\\"/\"}
    s=${s//\\\//\/}
    printf '%b' "$s"
}

# <flat> <path>: the value at the path, from json_flat, as plain text; fails
# when there is none
json_get() {
    local path value
    while IFS=$'\t' read -r path value; do
        if [[ "$path" == "$2" ]]; then
            [[ "$value" == null ]] && return 1
            json_text "$value"
            return
        fi
    done <<< "$1"
    return 1
}

# whether herdr has a client attached; clearing a window title nobody set
# changes nothing, and is refused when there is no client to clear it for.
# Fails when herdr isn't running at all.
attached() {
    local reply
    reply=$(api "$(request client.window_title.clear)") && [[ "$reply" == *'"result"'* ]] || return 2
    [[ "$reply" != *'"no_foreground_client"'* ]]
}

# <workspace id> <label>
rename_workspace() {
    api "$(request workspace.rename "{\"workspace_id\":$(quote "$1"),\"label\":$(quote "$2")}")" > /dev/null
}

# <entrypoint> [NAME=VALUE]...: one of the plugin's popups, with what it needs to know
popup() {
    local entrypoint=$1 env pair
    shift
    env="\"TELEMETRY_DIR\":$(quote "$LOGS")"
    for pair in "$@"; do
        env+=",$(quote "${pair%%=*}"):$(quote "${pair#*=}")"
    done
    api "$(request plugin.pane.open "{\"plugin_id\":$(quote "$PLUGIN"),\"entrypoint\":$(quote "$entrypoint"),\"placement\":\"popup\",\"focus\":true,\"env\":{$env}}")" > /dev/null
}

#-------------------------------------------------------------------------------
# recording

# quotes a field only when it needs it, as RFC 4180 has it
csv_field() {
    local -n _field=$1
    [[ "$_field" == *[,\"$'\n']* ]] && _field="\"${_field//\"/\"\"}\""
}

# <timestamp> <event> <session> <context>, the timestamp in RFC 3339
write_row() {
    local timestamp=$1 event=$2 session=$3 context=$4
    csv_field session
    csv_field context
    write_raw "$timestamp" "$event" "$session,$context"
}

# <timestamp> <event> <session and context, quoted as the records hold them>
write_raw() {
    local file="$LOGS/week.csv" week rolled=""
    mkdir -p "$LOGS"
    printf -v week '%(%G-W%V)T' -1
    read -r rolled 2>/dev/null < "$LOGS/.week"
    [[ "$rolled" == "$week" ]] || roll
    [ -s "$file" ] || echo "$HEADER" >> "$file"
    printf '%s,%s,%s\n' "$1" "$2" "$3" >> "$file"
}

# <seconds since 1970, or -1 for now> as RFC 3339; %z gives +hhmm, and RFC 3339 wants +hh:mm
stamp() {
    local s
    printf -v s '%(%Y-%m-%dT%H:%M:%S%z)T' "$1"
    echo "${s:0:22}:${s:22}"
}

now() {
    stamp -1
}

# <seconds since 1970> as HH:MM
clock() {
    printf '%(%H:%M)T' "$1"
}

append() {
    write_row "$(now)" "$@"
}

# a window named for an activity, in any case, is what the time went on, whatever
# the pane shows
label() {
    local window=${1,,} label
    for label in ${2:-$LABELS}; do
        if [[ "$window" == "${label,,}" ]]; then
            echo "$label"
            return
        fi
    done
    return 1
}

# <path> <trunk>: the branch checked out, or the folder outside git; the trunk
# branch says nothing about the work, so its folder name stands in. The home
# folder is only passed through, so it records nothing, and timesheet gives its
# time to wherever the work goes next.
work() {
    local branch
    [[ "$1" == "$HOME" ]] && return
    if branch=$(git -C "$1" symbolic-ref --short -q HEAD 2>/dev/null); then
        [[ " ${2:-main master} " == *" $branch "* ]] && branch="${1##*/}"
        echo "$branch"
    else
        git -C "$1" rev-parse --short HEAD 2>/dev/null || echo "${1/#$HOME/\~}"
    fi
}

# <variable> <session>: the session's name without a meeting's marks
unmark() {
    local _unmarked=$2
    [[ "$_unmarked" == "<"?*">" || "$_unmarked" == "["?*"]" ]] && _unmarked=${_unmarked:1:-1}
    printf -v "$1" '%s' "$_unmarked"
}

# <pane> <tab> <tab number> <labels>: the name given to the pane, or else to its
# tab; a tab nobody has named goes by its number
named() {
    local pane=$1 tab=$2 number=$3 labels=$4
    if [[ -n "$pane" ]]; then
        label "$pane" "$labels" || echo "$pane"
    elif [[ -n "$tab" && "$tab" != "$number" ]]; then
        label "$tab" "$labels" || echo "$tab"
    else
        return 1
    fi
}

# [pane]: only the pane in focus counts, so background panes finishing a command
# don't; without a pane, whichever has focus
record_pane() {
    local replies flat session name path ignore pane tab number context
    # a prompt behind the break's overlay is no sign anyone is back
    on_break && return 0
    attached || return 0

    if [[ -n "$1" ]]; then
        flat=$(json_flat "$(api "$(request pane.get "{\"pane_id\":$(quote "$1")}")")")
    else
        flat=$(json_flat "$(api "$(request pane.current)")")
    fi
    [[ "$(json_get "$flat" result.pane.focused)" == true ]] || return 0
    pane=$(json_get "$flat" result.pane.label)
    path=$(json_get "$flat" result.pane.foreground_cwd) || path=$(json_get "$flat" result.pane.cwd)

    mapfile -t replies < <(api \
        "$(request tab.get "{\"tab_id\":$(quote "$(json_get "$flat" result.pane.tab_id)")}")" \
        "$(request workspace.get "{\"workspace_id\":$(quote "$(json_get "$flat" result.pane.workspace_id)")}")")
    flat=$(json_flat "${replies[0]}")
    tab=$(json_get "$flat" result.tab.label)
    number=$(json_get "$flat" result.tab.number)
    session=$(json_get "$(json_flat "${replies[1]}")" result.workspace.label)

    unmark name "$session"
    ignore=$(option ignore)
    [[ -n "$name" && " $ignore " != *" $name "* ]] || return 0

    # an external meeting belongs to no project, so it goes down as a session of its own
    case "$session" in
        "["?*"]")
            append focus External Meeting
            return
            ;;
        "<"?*">")
            append focus "$name" Meeting
            return
            ;;
    esac

    context=$(named "$pane" "$tab" "$number" "$(option labels)") || context=$(work "$path" "$(option trunk)")
    append focus "$name" "$context"
}

# run by herdr's event hooks: whatever has focus now goes down, and a watcher
# that isn't running, as after the plugin is first installed, is started
on_event() {
    watching || start_watch
    record_pane
}


#-------------------------------------------------------------------------------
# rolling the week over

# The records go to week.csv, and the first record of each ISO week moves those
# from before its Monday into a file for their year, such as 2026.csv. A writer
# claims week.csv by renaming it to .rolling.<pid>.csv, and timesheet reads any
# such file left by a roll cut short, so no record goes missing on the way.

# <file>...: the records in time order with repeats folded together. Within a day,
# a record the same as the ones either side of it says nothing new, as timesheet
# counts a run of them as one stretch from its first to its last.
fold() {
    awk -F, '
        # RFC 3339 as seconds since 1970, as awk has no dates of its own
        function epoch(s,   y, m, d, offset, era, yoe, doe) {
            y = substr(s, 1, 4) + 0; m = substr(s, 6, 2) + 0; d = substr(s, 9, 2) + 0
            offset = 0
            if (substr(s, 20, 1) != "Z") {
                offset = substr(s, 21, 2) * 3600 + substr(s, 24, 2) * 60
                if (substr(s, 20, 1) == "-") offset = -offset
            }
            if (m <= 2) y--
            era = int(y / 400); yoe = y - era * 400
            doe = yoe * 365 + int(yoe / 4) - int(yoe / 100) + int((153 * ((m + 9) % 12) + 2) / 5) + d - 1
            return (era * 146097 + doe - 719468) * 86400 + substr(s, 12, 2) * 3600 + substr(s, 15, 2) * 60 + substr(s, 18, 2) - offset
        }
        $1 ~ /^[0-9][0-9][0-9][0-9]-[0-9][0-9]-[0-9][0-9]T/ { printf "%d\t%d\t%s\n", epoch($1), NR, $0 }
    ' "$@" | sort -t $'\t' -k1,1n -k2,2n | cut -f 3- | awk '
        function rest(s) { return substr(s, index(s, ",") + 1) }
        { line[NR] = $0 }
        END {
            # a topic names a meeting rather than marking a moment, so runs pass through it
            for (i = 1; i <= NR; i++) {
                topic = rest(line[i]) ~ /^topic,/
                if (!topic) {
                    for (next_one = i + 1; next_one <= NR && rest(line[next_one]) ~ /^topic,/; next_one++) {}
                    same_before = previous && substr(line[previous], 1, 10) == substr(line[i], 1, 10) && rest(line[previous]) == rest(line[i])
                    same_after = next_one <= NR && substr(line[next_one], 1, 10) == substr(line[i], 1, 10) && rest(line[next_one]) == rest(line[i])
                    previous = i
                    if (same_before && same_after) continue
                }
                if (line[i] == printed) continue
                print line[i]
                printed = line[i]
            }
        }
    '
}

# a lock left by a roll that never finished is taken over after ten minutes
lock_roll() {
    local lock="$LOGS/.rolling.lock"
    mkdir "$lock" 2>/dev/null && return
    [[ -n "$(find "$lock" -maxdepth 0 -mmin +10 2>/dev/null)" ]] || return 1
    rmdir "$lock" 2>/dev/null
    mkdir "$lock" 2>/dev/null
}

# <file> <first byte>: rows a writer added to a claimed file after it was read
# go back to the week
put_back() {
    local week="$LOGS/week.csv"
    (( $(wc -c < "$1") >= $2 )) || return 0
    [ -s "$week" ] || echo "$HEADER" >> "$week"
    tail -c +"$2" "$1" | grep -v '^timestamp' >> "$week"
}

roll() {
    local week monday claimed="$LOGS/.rolling.$$.csv" file year rows rest sizes=()
    mkdir -p "$LOGS"
    lock_roll || return 0
    printf -v week '%(%G-W%V)T' -1
    # Monday at noon, so a clock change in the week can't move it a day
    monday=$(date -d "$(printf '%(%Y-%m-%d)T' -1) 12:00 $(( $(printf '%(%u)T' -1) - 1 )) days ago" +%Y-%m-%d)
    [[ -s "$LOGS/week.csv" ]] && mv "$LOGS/week.csv" "$claimed"
    echo "$week" > "$LOGS/.week"

    shopt -s nullglob
    local claims=("$LOGS"/.rolling.*.csv)
    shopt -u nullglob
    if (( ${#claims[@]} )); then
        for file in "${claims[@]}"; do
            sizes+=("$(wc -c < "$file")")
        done
        rows=$(for i in "${!claims[@]}"; do head -c "${sizes[i]}" "${claims[i]}"; echo; done | grep -v '^timestamp' | grep .)
        # this week's records stay in the week
        rest=$(awk -v monday="$monday" '/^[0-9]/ && substr($0, 1, 10) >= monday' <<< "$rows")
        if [[ -n "$rest" ]]; then
            [ -s "$LOGS/week.csv" ] || echo "$HEADER" >> "$LOGS/week.csv"
            echo "$rest" >> "$LOGS/week.csv"
        fi
        for year in $(awk -v monday="$monday" '/^[0-9]/ && substr($0, 1, 10) < monday { print substr($0, 1, 4) }' <<< "$rows" | sort -u); do
            file="$LOGS/$year.csv"
            {
                echo "$HEADER"
                fold <(awk -v monday="$monday" -v year="$year" 'substr($0, 1, 10) < monday && substr($0, 1, 4) == year' <<< "$rows") \
                    "$([ -r "$file" ] && echo "$file" || echo /dev/null)"
            } > "$file.tmp" && mv "$file.tmp" "$file"
        done
        for i in "${!claims[@]}"; do
            put_back "${claims[i]}" $(( sizes[i] + 1 ))
            rm -f "${claims[i]}"
        done
    fi
    rmdir "$LOGS/.rolling.lock"
}


#-------------------------------------------------------------------------------
# meetings

# A workspace in a meeting wears it in its name, <name> for a project meeting and
# [name] for an external one, so the sidebar shows it and recording reads it.

# every workspace as its id, a tab and its name, one a line
workspaces() {
    local flat i id name
    flat=$(json_flat "$(api "$(request workspace.list)")")
    for (( i = 0; ; i++ )); do
        id=$(json_get "$flat" "result.workspaces.$i.workspace_id") || return 0
        name=$(json_get "$flat" "result.workspaces.$i.label")
        printf '%s\t%s\n' "$id" "$name"
    done
}

# the workspace in focus, as its id, a tab and its name
focused_workspace() {
    local flat id
    flat=$(json_flat "$(api "$(request pane.current)")")
    id=$(json_get "$flat" result.pane.workspace_id) || return 1
    flat=$(json_flat "$(api "$(request workspace.get "{\"workspace_id\":$(quote "$id")}")")")
    printf '%s\t%s\n' "$id" "$(json_get "$flat" result.workspace.label)"
}

# <mark>: every workspace renamed into an external meeting, given [], or out of any meeting
mark_sessions() {
    local id name bare
    while IFS=$'\t' read -r id name; do
        unmark bare "$name"
        [[ -n "$1" ]] && bare="[$bare]"
        [[ "$bare" == "$name" ]] || rename_workspace "$id" "$bare"
    done < <(workspaces)
}

external_meeting() {
    workspaces | cut -f 2 | grep -q '^\[.*\]$'
}

# an external meeting keeps when it began, to ask once it ends what it was about
external_begins() {
    mkdir -p "$LOGS"
    date +%s > "$LOGS/.external"
}

# the external meeting has ended, so ask what it was about, once, however many
# hooks see it end
external_ends() {
    local held="$LOGS/.external.$$" since
    mv "$LOGS/.external" "$held" 2> /dev/null || return 0
    since=$(< "$held")
    rm -f "$held"
    attached || return 0
    popup topic "TELEMETRY_SINCE=$since"
}

# <since>: runs in the popup. What the meeting was about goes down as its work in
# place of Meeting, recorded as a topic for the meeting that began then.
topic() {
    local about
    printf '\n  What was the external meeting from %s about?\n\n' "$(clock "$1")"
    printf '  Enter alone leaves it as Meeting\n\n  > '
    read -re about
    [[ -n "$about" ]] && write_row "$(stamp "$1")" topic External "$about"
    return 0
}

# a project meeting starts or ends in the workspace in focus; one starting ends
# any other meeting, external or not
toggle_meeting() {
    local id name
    IFS=$'\t' read -r id name < <(focused_workspace)
    [[ -n "$id" ]] || return 0
    if [[ "$name" == "<"?*">" ]]; then
        rename_workspace "$id" "${name:1:-1}"
    else
        external_meeting && external_ends
        mark_sessions ""
        unmark name "$name"
        rename_workspace "$id" "<$name>"
    fi
    record_pane
}

# an external meeting starts or ends for every workspace, ending any project meeting
toggle_external() {
    if external_meeting; then
        mark_sessions ""
        external_ends
        record_pane
    else
        mark_sessions "[]"
        record_pane
        # after its first record, so the topic is dated within the meeting
        external_begins
    fi
}


#-------------------------------------------------------------------------------
# breaks

# A break covers the whole screen until a key is pressed. While its overlay is up,
# .break holds its pid, so nothing behind it is taken for someone coming back.

# whether a break's overlay is up; one gone without tidying up, as when the
# machine was turned off, is no break
on_break() {
    local pid
    read -r pid 2>/dev/null < "$LOGS/.break" || return 1
    if [[ "$pid" =~ ^[0-9]+$ ]] && kill -0 "$pid" 2>/dev/null && [[ "$(command_of "$pid")" == *"$(basename "$SELF") overlay"* ]]; then
        return 0
    fi
    rm -f "$LOGS/.break"
    return 1
}

# <afk|lunch>: the break belongs to no project, so it goes down without a session
start_break() {
    [[ "$1" == afk || "$1" == lunch ]] || return 0
    on_break && return 0
    append "$1" "" ""
    popup break "TELEMETRY_BREAK=$1"
}

# block letters, five rows each, for the words a break shows
glyph() {
    case "$1" in
        A) GLYPH=(" ███ " "█   █" "█████" "█   █" "█   █") ;;
        C) GLYPH=(" ████" "█    " "█    " "█    " " ████") ;;
        F) GLYPH=("█████" "█    " "████ " "█    " "█    ") ;;
        H) GLYPH=("█   █" "█   █" "█████" "█   █" "█   █") ;;
        K) GLYPH=("█   █" "█  █ " "███  " "█  █ " "█   █") ;;
        L) GLYPH=("█    " "█    " "█    " "█    " "█████") ;;
        N) GLYPH=("█   █" "██  █" "█ █ █" "█  ██" "█   █") ;;
        U) GLYPH=("█   █" "█   █" "█   █" "█   █" " ███ ") ;;
    esac
}

# <word>: the word in block letters, in the middle of the screen
draw_word() {
    local word=${1^^} rows=("" "" "" "" "") i row lines cols
    for (( i = 0; i < ${#word}; i++ )); do
        glyph "${word:i:1}"
        for row in 0 1 2 3 4; do
            rows[row]+="${GLYPH[row]}  "
        done
    done
    read -r lines cols < <(stty size 2>/dev/null)
    printf '\e[2J\e[?25l'
    for row in 0 1 2 3 4; do
        printf '\e[%d;%dH%s' $(( (${lines:-24} - 5) / 2 + row + 1 )) $(( (${cols:-80} - ${#rows[row]} + 2) / 2 + 1 )) "${rows[row]% }"
    done
}

# <afk|lunch>: runs in the popup. Any key ends the break, and whatever is
# in focus then goes down, so the break ends now rather than at the next prompt.
overlay() {
    local key
    echo $$ > "$LOGS/.break"
    trap 'draw_word "$1"' WINCH
    trap 'rm -f "$LOGS/.break"' EXIT
    draw_word "$1"
    # a resize interrupts the wait, so it waits again
    until read -rsn1 key; do :; done
    rm -f "$LOGS/.break"
    record_pane
}


#-------------------------------------------------------------------------------
# watching

# <from> <to>: nothing ran between the two, as the machine was off or asleep, or
# herdr wasn't running. A gap shorter than the restart setting's minutes is a restart,
# which goes down as AFK; a longer one ends the day where the records stopped.
resume() {
    local from=$1 to=$2 restart
    [[ -n "$from" ]] && (( to > from )) || return 0
    restart=$(option restart)
    if (( to - from < ${restart:-15} * 60 )); then
        write_row "$(stamp "$from")" afk "" ""
    else
        write_row "$(stamp "$from")" away "" ""
    fi
}

# <pid>: the command it runs; slim Linux images have no ps, but always have /proc
command_of() {
    if [[ -r "/proc/$1/cmdline" ]]; then
        tr '\0' ' ' < "/proc/$1/cmdline"
    else
        ps -o args= -p "$1" 2>/dev/null
    fi
}

# <pid>: whether it is a watcher; the pid may since have gone to some other process
is_watcher() {
    [[ "$1" =~ ^[0-9]+$ ]] && kill -0 "$1" 2>/dev/null && [[ "$(command_of "$1")" == *"$(basename "$SELF") watch"* ]]
}

watching() {
    is_watcher "$(cat "$LOGS/.watcher" 2>/dev/null)"
}

# the watcher has a session of its own, so it outlives herdr long enough to say when it stopped
start_watch() {
    mkdir -p "$LOGS"
    setsid "$SELF" watch > /dev/null 2>&1 < /dev/null &
}

# herdr runs this as it starts. The shell hook finds the plugin through its state
# folder, which stays put wherever herdr installed the plugin.
start() {
    if [[ -n "$HERDR_PLUGIN_STATE_DIR" ]]; then
        mkdir -p "$HERDR_PLUGIN_STATE_DIR"
        ln -sfn "$(dirname "$(dirname "$SELF")")/telemetry.zsh" "$HERDR_PLUGIN_STATE_DIR/telemetry.zsh"
    fi
    start_watch
}

# <was> <now>: attaching logs whatever has focus, and detaching is away
check_clients() {
    [[ "$1" == "$2" ]] && return 0
    case "$2" in
        attached)
            record_pane
            ;;
        detached)
            [[ "$1" == attached ]] && append away "" ""
            ;;
    esac
}

# One watcher at a time, and a new one takes over from the one running, so an
# updated plugin is the one keeping watch once herdr restarts. Each look leaves
# the time in .alive, so a look that comes far later than it should, after the
# machine slept or the watcher was gone with herdr, knows where the gap began.
watch() {
    local pidfile="$LOGS/.watcher" alive="$LOGS/.alive" last now old clients="" was
    mkdir -p "$LOGS"
    old=$(cat "$pidfile" 2>/dev/null)
    is_watcher "$old" && kill "$old" 2>/dev/null
    echo $$ > "$pidfile"

    last=$(cat "$alive" 2>/dev/null)
    while true; do
        was=$clients
        attached
        case $? in
            0) clients=attached ;;
            1) clients=detached ;;
            *) break ;;
        esac
        now=$(date +%s)
        if [[ -n "$last" ]] && (( now - last > GAP )); then
            resume "$last" "$now"
        fi
        echo "$now" > "$alive"
        last=$now
        check_clients "$was" "$clients"
        check_quiet "$now" "$clients"
        sleep "$TICK"
    done

    # herdr has gone, so the day ends here
    append away "" ""
    date +%s > "$alive"
    rm -f "$pidfile"
}


#-------------------------------------------------------------------------------
# quiet spells

# No hook hears a key pressed, so the screen stands in for one: focus moving, or
# the pane in focus showing something new, means someone is there, unless an
# agent working in it is what changed it.
ACTIVITY=""
SEEN=""

# <now> <clients>: after the idle setting's minutes with nothing happening, 5
# unless set, ask whether anyone is there, once for each quiet spell. A break
# already says nobody is, and a meeting says where the time is going, so there
# is nothing to ask, and either ending starts the count again.
check_quiet() {
    local now=$1 after flat pane status workspace replies seen session bare idle
    if [[ "$2" != attached ]] || on_break; then
        ACTIVITY=$now
        return 0
    fi
    flat=$(json_flat "$(api "$(request pane.current)")")
    pane=$(json_get "$flat" result.pane.pane_id) || return 0
    status=$(json_get "$flat" result.pane.agent_status)
    workspace=$(json_get "$flat" result.pane.workspace_id)
    mapfile -t replies < <(api \
        "$(request pane.read "{\"pane_id\":$(quote "$pane"),\"source\":\"visible\"}")" \
        "$(request workspace.get "{\"workspace_id\":$(quote "$workspace")}")")
    seen="$pane"$'\n'"${replies[0]}"
    if [[ -z "$ACTIVITY" ]] || [[ "$seen" != "$SEEN" && ( "$status" != working || "$pane" != "${SEEN%%$'\n'*}" ) ]]; then
        ACTIVITY=$now
    fi
    SEEN=$seen

    session=$(json_get "$(json_flat "${replies[1]}")" result.workspace.label)
    unmark bare "$session"
    if [[ " $(option ignore) " == *" $bare "* || "$session" == "<"?*">" || "$session" == "["?*"]" ]]; then
        ACTIVITY=$now
        return 0
    fi
    idle=$(option idle)
    after=${TELEMETRY_IDLE_AFTER:-$(( ${idle:-5} * 60 ))}
    (( now - ACTIVITY >= after )) || return 0
    [[ "$(cat "$LOGS/.asked" 2>/dev/null)" == "$ACTIVITY" ]] && return 0
    echo "$ACTIVITY" > "$LOGS/.asked"

    popup ask "TELEMETRY_SINCE=$ACTIVITY" "TELEMETRY_SESSION=$session"
}

# <since> <session>: runs in the popup. No answer in two minutes, or no, leaves
# the time since anything last happened as UNATTENDED; once someone is back,
# they can say where they were.
ask() {
    local since=$1 session=$2 key where about
    printf '\n  Still there? Nothing has happened since %s.\n\n' "$(clock "$since")"
    printf '  [y] yes, carry on        [n] no, stepping away\n\n'
    printf '  No answer in two minutes counts as away.\n'
    if read -rsn1 -t 120 key && [[ "${key,,}" != n ]]; then
        return
    fi
    write_row "$(stamp "$since")" idle "" ""

    clear
    printf '\n  Away since %s, down as UNATTENDED for now.\n\n  Press any key when back.\n' "$(clock "$since")"
    read -rsn1

    clear
    # l, m, a label or anything typed still work, as before, without crowding the list
    printf '\n  Unattended since %s. Log activity:\n\n' "$(clock "$since")"
    printf '  [a] AFK\n'
    printf '  [e] External Meeting\n'
    printf '  [p] Project Meeting\n'
    printf '  [c] Continue Previous\n\n  > '
    read -re where
    case "${where,,}" in
        e|external|!meeting)
            clear
            printf '\n  What was the external meeting about?\n\n  Enter alone leaves it as Meeting\n\n  > '
            read -re about
            [[ -n "$about" ]] && where="e $about"
            ;;
    esac
    answer "$since" "$session" "$where"

    # the break ends now, rather than at the next prompt
    record_pane
}

# <since>: the session and work last in focus before a moment, as the records
# hold them, so they can be written again as they are. A spell can begin just
# after a week, a month or a year does, so the files before are looked through too.
last_focus() {
    local before month file files=()
    before=$(stamp "$1")
    for month in "$(date -d "$(printf '%(%Y-%m-01)T' "$1") -1 day" +%Y-%m)" "$(printf '%(%Y-%m)T' "$1")"; do
        for file in "$LOGS/$month.csv" "$LOGS/${month:0:4}.csv"; do
            [[ -r "$file" ]] && files+=("$file")
        done
    done
    for file in "$LOGS/week.csv" "$LOGS"/.rolling.*.csv; do
        [[ -r "$file" ]] && files+=("$file")
    done
    (( ${#files[@]} )) || return 1
    # an answer is written long after the spell it fills, so no file is in time order
    awk -v before="$before" '
        substr($0, 26, 7) == ",focus," && substr($0, 1, 25) <= before && substr($0, 1, 25) >= best {
            best = substr($0, 1, 25)
            found = substr($0, 33)
        }
        END { if (found == "") exit 1; print found }
    ' "${files[@]}"
}

# <since> <session> <answer>: where the time since a quiet spell began went. It is
# recorded a second after the spell began, so it takes UNATTENDED's place. A label
# goes to the session in focus when the spell began, or Unnamed without one.
answer() {
    local at session=${2:-Unnamed} where=$3 context
    at=$(stamp $(( $1 + 1 )))
    case "${where,,}" in
        "")
            ;;
        c|continue)
            # carrying on with what was in focus, or left UNATTENDED when nothing was
            if context=$(last_focus "$1"); then
                write_raw "$at" focus "$context"
            fi
            ;;
        a|afk)
            write_row "$at" afk "" ""
            ;;
        l|lunch)
            write_row "$at" lunch "" ""
            ;;
        p|m|meeting)
            write_row "$at" focus "$session" Meeting
            ;;
        e|external|!meeting)
            # an external meeting belongs to no project, as with prefix M
            write_row "$at" focus External Meeting
            ;;
        "e "?*|"external "?*)
            # and what it was about stands in for Meeting
            write_row "$at" focus External "${where#* }"
            ;;
        *)
            context=$(label "$where" "$(option labels)") || context=$where
            write_row "$at" focus "$session" "$context"
            ;;
    esac
}


#-------------------------------------------------------------------------------
# special commands

case "$ACTION" in
    record)
        record_pane "$1"
        ;;

    event)
        on_event
        ;;

    start)
        start
        ;;

    watch)
        watch
        ;;

    resume)
        resume "$1" "$2"
        ;;

    ask)
        ask "${1:-$TELEMETRY_SINCE}" "${2:-$TELEMETRY_SESSION}"
        ;;

    answer)
        answer "$1" "$2" "$3"
        ;;

    meeting)
        toggle_meeting
        ;;

    external)
        toggle_external
        ;;

    topic)
        topic "${1:-$TELEMETRY_SINCE}"
        ;;

    roll)
        roll
        ;;

    break)
        start_break "$1"
        ;;

    overlay)
        overlay "${1:-$TELEMETRY_BREAK}"
        ;;

    ""|--help|-h|help)
        show_help
        ;;

    *)
        echo -e "\033[31mUnknown action: $ACTION\033[0m"
        exit 1
        ;;
esac
