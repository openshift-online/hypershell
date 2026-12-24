# shellcheck shell=bash
# Take a nonblocking exclusive flock(2) on an already open descriptor.
# util-linux flock is not available on macOS. The lock belongs to the open file
# description, so it outlives this Python child while the caller keeps the
# descriptor open.
try_lock() {
  python3 -c 'import fcntl, sys; fcntl.flock(int(sys.argv[1]), fcntl.LOCK_EX | fcntl.LOCK_NB)' "$1" 2>/dev/null
}
