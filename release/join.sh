#!/bin/sh
# Puts nlink into ~/.nlink/bin. No root.
#
#   curl -fsSL @RELAY@/install | sh
#
# With the code of an invitation it accepts that, and does no more than it needs: no account, and nothing outside ~/.nlink.
#
#   curl -fsSL @RELAY@/join | sh -s -- CODE [--name NAME]
#
# or in two steps, to read this first and to keep the code out of the shell's history:
#
#   curl -fsSL @RELAY@/join -o join.sh
#   sh join.sh - < file-with-the-code
set -eu

fail() { echo "nlink: $*" >&2; exit 1; }

sums() { cat <<'S'
@SUMS@
S
}

sha256() {
    if command -v sha256sum >/dev/null; then sha256sum < "$1"
    elif command -v shasum >/dev/null; then shasum -a 256 < "$1"
    elif command -v openssl >/dev/null; then openssl dgst -sha256 -r < "$1"
    else fail "there is no sha256sum, shasum or openssl here to check the download with"
    fi | cut -d ' ' -f 1
}

fetch() {
    if command -v curl >/dev/null; then curl -fsSL "$1" -o "$2"
    elif command -v wget >/dev/null; then wget -q "$1" -O "$2"
    else fail "there is no curl or wget here"
    fi
}

# get FILE PROGRAM downloads one program, unless the right one is there. This computer's own is tried first.
get() {
    want=$(sums | sed -n "s/  $1\$//p")
    [ -n "$want" ] || fail "this script does not know $1"
    if [ -f "$2" ] && [ "$(sha256 "$2")" = "$want" ]; then return; fi
    [ -n "$new" ] || new=$(mktemp -d "$bin/.new-XXXXXX")
    fetch "@RELAY@/$1.gz" "$new/gz" || fail "could not download @RELAY@/$1.gz"
    gzip -dc < "$new/gz" > "$new/nlink$exe" || fail "the download is damaged: try again"
    [ "$(sha256 "$new/nlink$exe")" = "$want" ] || fail "the download is not the program this script was made for: try again"
    chmod 755 "$new/nlink$exe"
    if [ "$1" = "$file" ]; then "$new/nlink$exe" --version >/dev/null || fail "the program does not run here"; fi
    mv -f "$new/nlink$exe" "$2"
}

# on_path sees to it that typing nlink runs it, and prints what to do next.
on_path() {
    run=nlink first=
    if [ "$(command -v nlink || true)" = "$program" ]; then :
    elif [ -n "$exe" ]; then run="~/.nlink/bin/nlink" # install.ps1 is the one that sets the PATH of Windows
    else
        link=$HOME/.local/bin/nlink rc=
        case "${SHELL:-}" in
            */zsh) rc=${ZDOTDIR:-$HOME}/.zshrc ;;
            */bash) if [ "$os" = mac ]; then rc=$HOME/.bash_profile; else rc=$HOME/.bashrc; fi ;;
        esac
        case ":$PATH:" in *":$HOME/.local/bin:"*) local_bin=1 ;; *) local_bin= ;; esac
        there=$(ls -ld "$link" 2>/dev/null || true)
        case "$there" in "" | *" -> $program") ;; *) local_bin= ;; esac # somebody else's nlink
        if [ -n "$local_bin" ]; then
            mkdir -p "$HOME/.local/bin"
            ln -sf "$program" "$link"
        elif [ -n "$rc" ]; then
            if ! grep -qs '\.nlink/bin' "$rc"; then
                printf '\n%s\n' 'export PATH="$HOME/.nlink/bin:$PATH" # NaviiTunnel' >> "$rc"
                echo "Added ~/.nlink/bin to the PATH in $rc" >&2
            fi
            first="Open a new terminal, then:"
        else run="~/.nlink/bin/nlink"
        fi
    fi
    next=config # a page in the browser, so it needs a screen
    if [ "$os" = linux ] && [ -z "${DISPLAY:-}${WAYLAND_DISPLAY:-}" ]; then next=login; fi
    printf '\n%s\n\n  %s %s\n' "${first:-Next:}" "$run" "$next" >&2
}

main() {
    exe=
    case "$(uname -s)" in
        Linux) os=linux ;;
        Darwin) os=mac ;;
        MINGW* | MSYS* | CYGWIN*) os=windows exe=.exe ;; # Git Bash; for PowerShell there is @RELAY@/install.ps1
        *) fail "there is no program for $(uname -s) here, only for Linux, Mac and Windows" ;;
    esac
    case "$(uname -m)" in
        x86_64 | amd64) arch=amd64 ;;
        aarch64 | arm64) arch=arm64 ;;
        *) fail "there is no program for $(uname -m) here, only for x86_64 and arm64" ;;
    esac
    file=nlink-$os-$arch
    [ -n "${HOME:-}" ] || fail "HOME is not set"

    umask 077
    bin=$HOME/.nlink/bin
    program=$bin/nlink$exe
    new=
    trap '[ -z "$new" ] || rm -rf "$new"' EXIT # here and not in get: in zsh it runs when the function ends
    trap 'exit 1' HUP INT TERM
    mkdir -p "$bin"
    get "$file" "$program"
    echo "$("$program" --version)  $program" >&2
    if [ $# -gt 0 ] || [ -n "${NLINK_INVITE:-}" ]; then
        "$program" join "$@" --relay "@RELAY@"
        return
    fi
    for other in nlink-linux-amd64 nlink-linux-arm64 nlink-mac-amd64 nlink-mac-arm64; do # what  nlink add  puts on machines
        if [ "$other" != "$file" ]; then get "$other" "$bin/$other"; fi
    done
    on_path
}

# The last line, so that a download cut short does nothing.
main "$@"
