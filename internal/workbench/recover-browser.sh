# Copy an idle pre-upgrade Firefox profile into a new, private display.
# Read as the old owner and unpack as the current user. Never modify the source.
set -euo pipefail
umask 077
root="$HOME/.local/share/desktop-profiles"
mkdir -p "$root"
stage=$(mktemp -d "$root/.restore.XXXXXXXX")
trap 'rm -rf -- "$stage"' EXIT
target="$stage/home/.mozilla/firefox/default"
mkdir -p "$target"
sudo -n -H -u cage-browser python3 -I -c '
import fcntl, os, sys, tarfile
os.chdir(os.path.expanduser("~/.mozilla/firefox/default"))
if not os.path.isfile("places.sqlite"):
    raise SystemExit(1)
if os.path.exists(".parentlock"):
    lock = open(".parentlock", "r+b")
    fcntl.lockf(lock, fcntl.LOCK_EX | fcntl.LOCK_NB)
def include(entry):
    if entry.name in ("./lock", "./.parentlock", "./parent.lock"):
        return None
    return entry if entry.isfile() or entry.isdir() else None
with tarfile.open(fileobj=sys.stdout.buffer, mode="w|") as archive:
    archive.add(".", filter=include)
' | tar --no-same-owner -xf - -C "$target"
test -s "$target/places.sqlite"
test ! -e "$root/$id"
mv -T -- "$stage" "$root/$id"
trap - EXIT
