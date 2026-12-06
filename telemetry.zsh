# Source from .zshrc. Every prompt logs focus, so cd through any alias, and git switch, are caught

[[ $HERDR_ENV == 1 && -n $HERDR_PANE_ID ]] || return 0

typeset -g _telemetry_script=${${(%):-%x}:A:h}/scripts/telemetry.sh
_telemetry_record() { "$_telemetry_script" record "$HERDR_PANE_ID" &>/dev/null &! }

autoload -Uz add-zsh-hook
add-zsh-hook precmd _telemetry_record
