#!/usr/bin/env zsh

# <request>...: each request in turn on herdr's API socket, and each response on
# a line of its own. Bash cannot open a Unix socket, and zsh, which the prompt
# hook needs anyway, can.

zmodload zsh/net/socket 2>/dev/null || exit 1

if [[ -n $HERDR_SOCKET_PATH ]]; then
    socket=$HERDR_SOCKET_PATH
elif [[ -n $HERDR_SESSION ]]; then
    socket=${XDG_CONFIG_HOME:-$HOME/.config}/herdr/sessions/$HERDR_SESSION/herdr.sock
else
    socket=${XDG_CONFIG_HOME:-$HOME/.config}/herdr/herdr.sock
fi

# herdr answers one request on each connection, then closes it
for request in "$@"; do
    zsocket $socket 2>/dev/null || exit 1
    fd=$REPLY
    print -r -- $request >&$fd
    # a server that stops answering must not leave a prompt's hook waiting on it
    IFS= read -r -t 5 line <&$fd || exit 1
    exec {fd}<&-
    print -r -- $line
done
