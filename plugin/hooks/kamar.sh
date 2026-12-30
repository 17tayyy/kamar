# Runs the kamar of this computer, wherever it is: the one that wrote its path in the file below, as kamar plugin
# install and kamar worker do, or else the one on the PATH, or else the one where install.sh puts it by default.
k=$(cat "${XDG_STATE_HOME:-$HOME/.local/state}/kamar/program" 2>/dev/null)
[ -f "$k" ] && [ -x "$k" ] || k=$(command -v kamar) || k=$HOME/.local/bin/kamar
exec "$k" "$@"
