# tmux-telemetry

Keeps a log of where the working day went, without changing how you work. A
[herdr](https://herdr.dev) plugin, it assumes one workspace per project: every
switch between workspaces, tabs and panes is logged with the workspace's name and
the git branch in focus, or the folder when outside a repository. A shell hook
also logs each prompt, so `cd` through any alias, and `git switch`, are picked up
without wrapping either.

Panes in the background, anything while no client is attached, and ignored
workspaces log nothing. Detaching herdr counts as away.

Name a pane or a tab to say what the time is going on, and that goes down in
place of the branch, whatever the pane shows. A pane's name comes before its
tab's, and a tab named only by its number counts as unnamed. Bench, Research and
Hardware, in any case, go down in that case, so `research` and `Research` are the
same work.

### Breaks

Prefix `\` steps away from the keyboard and prefix `|` goes to lunch, with the
key bindings from [Install](#install). Either covers the whole screen with AFK or
LUNCH until any key is pressed, which ends the break and goes back to whatever
is in focus. Breaks belong to no workspace: timesheet lists them but leaves them
out of every total. Nothing behind the overlay, such as a command finishing at a
prompt, counts as being back.

### Meetings

Prefix `m` starts a meeting about the project in focus: its workspace shows as
`<Minecraft>`, and the time goes down as Meeting for that workspace, whatever the
pane shows, so you can carry on doodling. Prefix `M` starts an external meeting,
which belongs to no project: every workspace shows as `[Minecraft]`, and the time
goes down as Meeting under a session of its own, External. The same key again
ends the meeting, and starting one ends any other. Ending an external meeting
opens a popup asking what it was about, and the answer stands in for Meeting as
its work; Enter alone leaves it as Meeting. A project meeting stays as Meeting.

### When the day ends

A watcher runs beside herdr, started with it, and an updated plugin's watcher
takes over the next time herdr starts. The day ends when herdr stops, or where
the records stopped when the machine was turned off or hibernated. A gap shorter
than `restart` minutes, from restarting the machine or herdr, goes down as AFK
instead.

### Quiet spells

herdr says nothing of keys pressed, so the screen stands in for them: after
`idle` minutes with focus staying put and the pane in focus showing nothing new,
a popup asks whether anyone is still there, unless a break or a meeting is on.
Output from an agent herdr sees working in the pane doesn't count, but any other,
such as a build's or a clock's, does. No, or no answer in two minutes, records
the time since anything last happened as UNATTENDED. On coming back, a second popup asks where you were:
`a` for AFK, `e` for an external meeting, recorded under External and asked what
it was about, `p` for a
meeting about the workspace in focus, recorded as Meeting, or `c` to carry on with whatever was in focus before, as one stretch
with it. It also takes `l` for lunch, `m` for Meeting, or anything typed, which
goes to the workspace in focus. Enter alone leaves it UNATTENDED, to fill in
later from `timesheet -i`, where `enter` or `e` on the entry asks with the same
choices.

`timesheet`, built from this repository, turns the records into a report: the
time spent on each session and branch, a pie chart of the sessions beside the
average day, a timeline of every day, and an interactive view to browse it all.
It also keeps a reflection on each project, written by hand, on what was done in
it and how it went.

[![Copier](https://img.shields.io/endpoint?url=https://raw.githubusercontent.com/copier-org/copier/master/img/badge/badge-grayscale-inverted-border-orange.json)](https://github.com/karshosphere/template-go)


## Install

It needs herdr 0.9.5 or later, and zsh, which the plugin also uses to reach
herdr's socket.

```sh
herdr plugin install karnull/tmux-telemetry
```

Or from a clone, `herdr plugin link /path/to/tmux-telemetry`. Restart herdr
afterwards, so the plugin's watcher starts with it.

Then, for the prompt hook, in `.zshrc`:

```zsh
telemetry_hook=${XDG_STATE_HOME:-$HOME/.local/state}/herdr/plugins/telemetry/telemetry.zsh
[[ -r $telemetry_hook ]] && source "$telemetry_hook"
```

The plugin links the hook there as herdr starts, wherever herdr installed it. It
only reaches shells started after that. Only zsh is supported.

herdr leaves key bindings to its own config, so add the plugin's to
`~/.config/herdr/config.toml`, choosing other keys if you like:

```toml
[[keys.command]]
key = "prefix+m"
type = "plugin_action"
command = "telemetry.meeting"

[[keys.command]]
key = "prefix+shift+m"
type = "plugin_action"
command = "telemetry.external"

[[keys.command]]
key = "prefix+backslash"
type = "plugin_action"
command = "telemetry.afk"

[[keys.command]]
key = "prefix+|"
type = "plugin_action"
command = "telemetry.lunch"
```

`herdr server reload-config` picks them up.

### From tmux

The tmux plugin is gone: herdr workspaces stand where tmux sessions did, and
records from before carry on into the same reports. The options move from
`@telemetry-*` in `tmux.conf` to the plugin's `config.toml`, under their names
without the prefix, and the `-key` options become the bindings above. Panes and
tabs are recorded by any name given to them, where tmux only took the label
names, and a workspace named Internal is no longer special: name its tabs
instead. The `.zshrc` line changes to the one above.

For `timesheet`, take the binary for your system from the latest release, or
build it with `make build`, which needs Go 1.26 or later.


## Options

Options go in `config.toml` in the plugin's config folder, which
`herdr plugin config-dir telemetry` prints, one to a line:

```toml
ignore = "Scratch Dotfiles"
idle = 10
```

| Option    | Default                   | What it does                                                             |
|-----------|---------------------------|--------------------------------------------------------------------------|
| `ignore`  | empty                     | workspaces never logged, space separated                                 |
| `trunk`   | `main master`             | branches recorded by folder name, space separated                        |
| `labels`  | `Bench Research Hardware` | names written in this case whatever case a pane or tab gives them        |
| `idle`    | `5`                       | minutes with nothing happening before asking whether anyone is there     |
| `restart` | `15`                      | minutes a gap can last and still be a restart, recorded as AFK           |

The records go to `$XDG_STATE_HOME/telemetry`, or to `$TELEMETRY_DIR` when set,
and the reflections to `projects/` in the same folder.


## Records

The week's records go to `week.csv`. The first record of each week, from Monday,
moves those from the weeks before into a file for their year, such as
`2026.csv`. On the way, repeats are folded together: a pane opened, or a switch
back and forth within the same work, can log the same session and work many
times over, and within a day a record the same as the ones either side of it
says nothing new, so only the first and last of each run are kept. Every total
and stretch comes out as it did. Monthly files, such as `2026-11.csv`, from
before this layout are still read.

```csv
timestamp,event,session,context
2026-11-10T09:05:12+11:00,focus,Minecraft,chore/get-started
2026-11-10T12:01:40+11:00,away,,
2026-11-10T13:32:08+11:00,focus,Cyberpunk,~/notes
```

| Column      | What it holds                                                                                                                                                                                               |
|-------------|-------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------------|
| `timestamp` | RFC 3339, with the offset                                                                                                                                                                                   |
| `event`     | `focus` when a pane gains focus or shows a prompt, `away` on detach, `lunch` and `afk` for a break and a restart, `idle` for a quiet spell, `topic` for what an external meeting begun then was about |
| `session`   | the herdr workspace; the column keeps its name from the tmux plugin                                                                                                                                         |
| `context`   | the pane's name, else the tab's; else the git branch; the folder name on the trunk; the folder outside git; empty at home                                                                                   |

## timesheet

Without a period, `timesheet` reports the previous week.

```sh
timesheet --day --current        # today so far
timesheet --day                  # yesterday
timesheet --day 11/04/2026       # the 11th of April
timesheet --week 25,2026         # ISO week 25 of 2026
timesheet --week --current       # this week so far
timesheet --month "April 2026"
timesheet --year --current       # this year so far
timesheet 2026-W25               # a period on its own is read by its form
timesheet --since monday         # a range, to today unless --until says
```

`--day`, `--week`, `--month` and `--year` take a period of their own, or pair
with `--current` or `--previous` (the default) on their own. Short options group
the POSIX way, so `-cd` is today and `-pm` the previous month.

| Period    | Forms it takes                                                      |
|-----------|---------------------------------------------------------------------|
| `--day`   | `11/04/2026`, `11/04`, `2026-04-11`, `today`, `yesterday`, `monday` |
| `--week`  | `25,2026`, `2026-W25`, `W25`, `25`, or any day in the week          |
| `--month` | `04/2026`, `2026-04`, `April 2026`, `april`, `4`, or any day in it  |
| `--year`  | `2026`, or any day in it                                            |

Days go day first, so `11/04/2026` is the 11th of April. Weeks are ISO weeks,
Monday to Sunday, and a weekday name is the latest one, today included. Without
`--day`, `--week`, `--month` or `--year`, a number of four digits reads as a
year, a shorter one could be any of the others and is refused, and `04/2026`
reads as a month.

| Option                | What it does                                                     |
|-----------------------|------------------------------------------------------------------|
| `-s`, `--since`       | first day of a range, in any form `--day` takes                  |
| `-u`, `--until`       | last day of a range, today unless set                            |
| `--session`           | only this session, or `afk` or `lunch`, with every stretch of it |
| `--work`              | only this branch, folder or label, with every stretch of it      |
| `-t`, `--timetable`   | add each day's timetable to the report                           |
| `-i`, `--interactive` | browse the report in the terminal                                |
| `-f`, `--format`      | `text`, `json` for the whole report, `csv` for one row an entry  |
| `--colour`            | `auto`, `always` or `never`; `NO_COLOR` is honoured              |
| `--dir`               | where the records are, for `timesheet project` too               |

Without colour, from `NO_COLOR`, a pipe or `--colour never`, sessions stand
apart by glyph instead.

Errors go to stderr as `timesheet: message`. A mistake in the options exits with
status 2, and any other failure with 1. `timesheet completion zsh` (or `bash`,
`fish`, `powershell`) prints shell completions, and `timesheet man` a manual page.

### How the time is counted

* A day runs from its first record to its last, with no fixed hours.
* Records in a row with the same session and branch make one stretch, which lasts
  until the next change. The last stretch of a day ends at its last record.
* Time at home, or anywhere for less than a minute, is only passing through: it
  goes to the next place the work stays, from when it started. A quick hop away
  and straight back leaves one stretch, and passing through just before a detach
  or the end of the day isn't counted.
* Detaching herdr counts as away until the next record.
* External, for meetings that belong to no project, comes after every project,
  just above AFK and the other breaks.
* The totals table keeps each session's rows together, the sessions longest first
  and their work longest first within each.
* Beside the pie chart, a table of averages gives the typical day: when work
  started and stopped, from the first and last work of each weekday that had
  some; lunch, over the days with a lunch break; and AFK, over every day.
* AFK, lunch breaks and UNATTENDED time show in the totals table, the timetables
  and the timeline, AFK as a faint `z`, lunch as faint dots and UNATTENDED as
  faint question marks, but are left out of each session's total, the pie chart
  and every day's total. Each has its own total in the report's heading, and JSON
  and CSV mark them with `counted` false.

### Projects

`timesheet project` looks at each session as a project across every record kept,
rather than a period, and keeps a reflection on each: what was really done in it,
what went well, and what was learnt.

```sh
timesheet project list               # every project, the latest worked on first
timesheet project show Minecraft     # its dates, time, work by branch and month, and reflection
timesheet project reflect Minecraft  # write its reflection in $EDITOR
timesheet project reflect            # list them numbered, and ask which
```

`list`, which `timesheet project` runs on its own, numbers the projects and shows
the first and last day each was worked on, on how many days, the time counted,
and when its reflection was last written. `-f json` gives the same with each
project's work. External holds meetings that belong to no project, so it isn't
listed.

`reflect` opens the reflection in `$VISUAL` or `$EDITOR`, or `vi` without either,
and saves it on quitting. A first reflection starts from a heading for each of
what was done, what went well, what would be done differently and what was
learnt, to keep or delete. Below a scissors line, the draft shows what the records
say about the project: its dates, its time, and every branch, folder and label in
it, with when each was first and last worked on, to write from. Nothing below the
line is saved. Emptying the reflection, or quitting the editor with an error,
leaves it as it was, and a draft the editor failed on is kept for its contents.

Without a project, `reflect` and `show` list every one, numbered, and ask which,
by its number or its name. Names are matched in any case, and complete in the
shell.

Reflections are Markdown, one file for each project, in `projects/` beside the
records, such as `projects/Minecraft.md`, and can be read, kept in git or edited
there directly. A project with a reflection but no records, such as one whose
records were moved, is still listed.

### Interactive

`timesheet -i` opens on the period the options pick, and reads the records again
every 30 seconds while the period is still going. With `--session` or `--work`
it opens straight onto that work's detail.

Click anything to see every stretch spent on it across the period: a totals row,
a legend entry for the whole session, a day's entry, or a spot on any timeline.
The detail lists each day's stretches, such as `12:35 - 17:45`, beside a timeline
marking them among the rest of the day. A session's detail lists its work, and
clicking one opens that work's own. The detail stays open moving between
periods, so the same work can be followed week to week.

| Key                | What it does                                  |
|--------------------|-----------------------------------------------|
| `tab`, `1` `2` `3` | summary, days, timeline                       |
| `←` `→`, `h` `l`   | the period before or after                    |
| `d` `w` `m` `y`    | switch to a day, a week, a month or a year    |
| `c`                | back to the current period                    |
| `↑` `↓`, `j` `k`   | move through the totals or the days           |
| `J` `K`            | move through the day's entries                |
| `enter`, click     | every stretch of the row under the cursor     |
| `enter`, `e`       | say where an UNATTENDED entry went            |
| `s`                | every stretch of its whole session            |
| `esc`              | back a step, or close the detail              |
| `r`                | read the records again                        |
| `?`                | every key                                     |
| `q`                | quit                                          |


## Development

```sh
make build            # timesheet into build/
make test             # timesheet's tests, then the plugin's in tests/
make format           # format in place; make format-dry-run lists what needs it
make release          # cross-compile each release target into dist/
```

`tests/record.sh`, `tests/watch.sh` and `tests/idle.sh` drive a private herdr
server with a client attached, and need herdr, zsh, git and python3, and
`tests/roll.sh` builds timesheet to check a roll changes nothing it reports, all
of which the dev container has. CI runs the four make targets in
the dev container on every pull request, and publishes a release on each merge
to main, with its version worked out from the commit messages.

* [Project Structure](docs/project_structure.md): repository layout and package
  responsibilities

The Go side comes from [template-go](https://github.com/karshosphere/template-go).
To bring in a newer release of it:

```sh
copier update --defaults --answers-file .copier-go-answers.yml
```


## Licence

Apache 2.0, see [LICENSE](LICENSE).
