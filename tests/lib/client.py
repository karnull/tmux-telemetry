"""A herdr client on a pty for as long as asked, typing whatever reaches the fifo.

client.py <seconds> <fifo>; escapes such as \\x02 for ctrl+b are understood.
"""

import fcntl
import os
import pty
import select
import struct
import sys
import termios
import time

pid, fd = pty.fork()
if pid == 0:
    os.execvp("herdr", ["herdr"])
fcntl.ioctl(fd, termios.TIOCSWINSZ, struct.pack("HHHH", 40, 120, 0, 0))
fifo = os.open(sys.argv[2], os.O_RDONLY | os.O_NONBLOCK)
end = time.time() + float(sys.argv[1])
while time.time() < end:
    ready, _, _ = select.select([fd, fifo], [], [], 0.2)
    if fd in ready:
        try:
            os.read(fd, 65536)
        except OSError:
            break
    if fifo in ready:
        keys = os.read(fifo, 1024)
        if keys:
            os.write(fd, keys.decode().encode("latin-1", "backslashreplace").decode("unicode_escape").encode())
