#!/usr/bin/env bash

# A quiet spell asks whether anyone is there; away leaves it UNATTENDED until
# whoever is back says where they were

for tool in python3 herdr zsh setsid; do
    command -v "$tool" >/dev/null || { echo "idle: skipped, needs $tool"; exit 0; }
done

source "$(dirname "${BASH_SOURCE[0]}")/lib/herdr.bash"

export TZ=UTC
failed=0

rows() { grep -hv '^timestamp' "$TELEMETRY_DIR"/*.csv; }

check() {
    if [ "$2" == "$3" ]; then
        return
    fi
    echo "idle: $1"
    diff -u <(echo "$3") <(echo "$2")
    failed=1
}

# each answer, a second after the spell began at 2001-09-09T01:46:40Z
for where in "" a lunch p m e "e quarterly planning" bench "fixing the printer"; do
    "$ROOT/scripts/telemetry.sh" answer 1000000000 Minecraft "$where"
done
"$ROOT/scripts/telemetry.sh" answer 1000000000 "" Meeting
check "answers" "$(rows)" "$(printf '%s\n' \
    '2001-09-09T01:46:41+00:00,afk,,' \
    '2001-09-09T01:46:41+00:00,lunch,,' \
    '2001-09-09T01:46:41+00:00,focus,Minecraft,Meeting' \
    '2001-09-09T01:46:41+00:00,focus,Minecraft,Meeting' \
    '2001-09-09T01:46:41+00:00,focus,External,Meeting' \
    '2001-09-09T01:46:41+00:00,focus,External,quarterly planning' \
    '2001-09-09T01:46:41+00:00,focus,Minecraft,Bench' \
    '2001-09-09T01:46:41+00:00,focus,Minecraft,fixing the printer' \
    '2001-09-09T01:46:41+00:00,focus,Unnamed,Meeting')"
rm -rf "$TELEMETRY_DIR"

# carrying on gives the spell to what was last in focus before it, and nothing
# when nothing was
"$ROOT/scripts/telemetry.sh" answer 1000000000 Minecraft c
check "nothing to carry on" "$(rows 2>/dev/null)" ""
mkdir -p "$TELEMETRY_DIR"
printf '%s\n' 'timestamp,event,session,context' \
    '2001-09-09T01:40:00+00:00,focus,Minecraft,"notes, drafts"' \
    '2001-09-09T01:45:00+00:00,focus,Cyberpunk,feat/chrome' \
    '2001-09-09T01:46:40+00:00,idle,,' \
    '2001-09-09T01:50:00+00:00,focus,Roblox,main' \
    '2001-09-09T01:20:00+00:00,focus,Roblox,filled in late' > "$TELEMETRY_DIR/2001-09.csv"
"$ROOT/scripts/telemetry.sh" answer 1000000000 Minecraft continue
check "carry on" "$(rows | tail -n 1)" '2001-09-09T01:46:41+00:00,focus,Cyberpunk,feat/chrome'
printf '%s\n' 'timestamp,event,session,context' '2001-08-31T23:59:00+00:00,focus,Minecraft,"notes, drafts"' > "$TELEMETRY_DIR/2001-08.csv"
"$ROOT/scripts/telemetry.sh" answer 999302400 Roblox c
check "carry on from the month before" "$(rows | tail -n 1)" '2001-09-01T00:00:01+00:00,focus,Minecraft,"notes, drafts"'
rm "$TELEMETRY_DIR/2001-08.csv"
printf '%s\n' 'timestamp,event,session,context' '2001-08-31T23:58:00+00:00,focus,Cyberpunk,rolled' > "$TELEMETRY_DIR/2001.csv"
"$ROOT/scripts/telemetry.sh" answer 999302400 Roblox c
check "carry on from a year rolled over" "$(rows | tail -n 1)" '2001-09-01T00:00:01+00:00,focus,Cyberpunk,rolled'
rm -rf "$TELEMETRY_DIR"

# quiet on a break asks nothing, as nobody is there, and nor does it in a
# meeting, which says where the time is going
# attaching takes three seconds, so a spell is longer than that
export TELEMETRY_TICK=1 TELEMETRY_IDLE_AFTER=5
for away in "afk Work" "lunch Work" "- <Work>" "- [Work]"; do
    herdr_up
    workspace "${away#* }" "$SCRATCH" > /dev/null
    sleep 1
    attach 12
    # prefix \ and | take AFK and lunch
    case "${away% *}" in
        afk) press '\x02\\' 7 ;;
        lunch) press '\x02|' 7 ;;
        *) sleep 7 ;;
    esac
    [ -e "$TELEMETRY_DIR/.asked" ] && { echo "idle: $away should not be asked about"; failed=1; }
    if [[ "${away% *}" != - ]] && ! grep -q ",${away% *},," "$TELEMETRY_DIR"/week.csv; then
        echo "idle: prefix should have started ${away% *}"
        failed=1
    fi
    down
    rm -rf "$TELEMETRY_DIR"
done

# a client goes quiet, says it is stepping away, comes back and says it was AFK
herdr_up
workspace Work "$SCRATCH" > /dev/null
sleep 1
attach 18
sleep 5
press n 2
press x 1
press 'a\r' 3

events=$(rows | cut -d, -f2 | grep -v focus)
check "away, then AFK" "$events" "$(printf '%s\n' idle afk)"
idle=$(rows | grep ',idle,' | cut -d, -f1)
afk=$(rows | grep ',afk,' | cut -d, -f1)
if [[ -z "$idle" || "$(date -d "$afk" +%s)" != "$(( $(date -d "$idle" +%s) + 1 ))" ]]; then
    echo "idle: AFK should begin a second after the spell, got $idle and $afk"
    failed=1
fi
check "back at work after answering" "$(rows | tail -n 1 | cut -d, -f2,3)" "focus,Work"

down
rm -rf "$TELEMETRY_DIR"

# a screen that keeps changing means someone is there, unless an agent working
# in the pane is what changes it
herdr_up
pane=$(pane_of "$(workspace Work "$SCRATCH")")
sleep 1
herdr pane run "$pane" 'while sleep 0.5; do date +%N; done' > /dev/null
attach 30
sleep 5
[ -e "$TELEMETRY_DIR/.asked" ] && { echo "idle: a changing screen should not be asked about"; failed=1; }
herdr pane report-agent --source test --agent tester --state working "$pane" > /dev/null
sleep 8
[ -e "$TELEMETRY_DIR/.asked" ] || { echo "idle: an agent working alone should be asked about"; failed=1; }

(( failed )) && exit 1
echo "idle: ok"
