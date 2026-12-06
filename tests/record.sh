#!/usr/bin/env bash

# Drives a private herdr server with a real client attached, and checks what gets logged

for tool in python3 herdr zsh git setsid; do
    command -v "$tool" >/dev/null || { echo "record: skipped, needs $tool"; exit 0; }
done

source "$(dirname "${BASH_SOURCE[0]}")/lib/herdr.bash"

mkdir -p "$SCRATCH/repo" "$SCRATCH/plain" "$SCRATCH/Widget"
git -C "$SCRATCH/repo" init -q -b feat/test
git -C "$SCRATCH/Widget" init -q -b main
echo 'ignore = "Scratch"' > "$CONFIG"

herdr_up
work=$(workspace Work "$SCRATCH/repo")
other=$(workspace Other "$SCRATCH/plain")
scratch=$(workspace Scratch "$SCRATCH/plain")
sleep 2
attach 90

herdr workspace focus "$other" > /dev/null; sleep 1
run "$(pane_of "$other")" 'cd /'
run "$(pane_of "$other")" "cd $SCRATCH/Widget"
run "$(pane_of "$other")" 'cd ~'
# an ignored workspace logs nothing
herdr workspace focus "$scratch" > /dev/null; sleep 1
run "$(pane_of "$scratch")" 'true'
herdr workspace focus "$work" > /dev/null; sleep 1
pane=$(pane_of "$work")
tab=$(herdr tab list --workspace "$work" | grep -o '"tab_id":"[^"]*"' | head -n 1 | cut -d'"' -f4)

# a tab's name is its work, a label in the label's own case; the pane's name
# comes before the tab's, and a tab named back to its number has none
herdr tab rename "$tab" research > /dev/null; sleep 1
herdr pane rename "$pane" notes > /dev/null
run "$pane" 'true'
herdr pane rename "$pane" --clear > /dev/null
run "$pane" 'true'
herdr tab rename "$tab" 1 > /dev/null; sleep 1

# prefix \ and | take a break until a key is pressed
press '\x02\\'
# a prompt behind the overlay is no sign anyone is back
run "$pane" 'true'
press x
press '\x02|'
press '\r'

# prefix m and M start and end a project meeting and an external one
press '\x02m'
press '\x02M'
external=$(herdr workspace list | grep -o '"label":"[^"]*"' | cut -d'"' -f4 | sort | xargs)
press '\x02m'
press '\r'
press '\x02m'
press '\x02M'
press '\x02M'
# answered once the meeting is over, so written after, but dated to its start
press 'planning\r'

# a trunk set with no ignore list must still be read as the trunk
echo 'trunk = "feat/test"' > "$CONFIG"
run "$pane" 'true'
# detaching is away
press '\x02q' 3

actual=$(cut -d, -f 2- "$TELEMETRY_DIR"/*.csv | uniq)
behind=$(awk -F, '$2 == "afk" { on = 1; next } $2 == "lunch" { on = 0 } on' "$TELEMETRY_DIR"/*.csv | uniq | wc -l)
expected=$(printf '%s\n' \
    'event,session,context' \
    'focus,Work,feat/test' \
    "focus,Other,$SCRATCH/plain" \
    'focus,Other,/' \
    'focus,Other,Widget' \
    'focus,Other,' \
    'focus,Work,feat/test' \
    'focus,Work,Research' \
    'focus,Work,notes' \
    'focus,Work,Research' \
    'focus,Work,feat/test' \
    'afk,,' \
    'focus,Work,feat/test' \
    'lunch,,' \
    'focus,Work,feat/test' \
    'focus,Work,Meeting' \
    'focus,External,Meeting' \
    'focus,Work,Meeting' \
    'focus,Work,feat/test' \
    'focus,External,Meeting' \
    'focus,Work,feat/test' \
    'topic,External,planning' \
    'focus,Work,repo' \
    'away,,')

if [ "$external" != "[Other] [Scratch] [Work]" ]; then
    echo "record: an external meeting should mark every workspace, got $external"
    exit 1
fi

if [ "$behind" != 1 ]; then
    echo "record: only the key ending AFK should log focus, got $behind records"
    exit 1
fi

if [ "$actual" == "$expected" ]; then
    echo "record: ok"
else
    echo "record: failed"
    diff -u <(echo "$expected") <(echo "$actual")
    exit 1
fi
