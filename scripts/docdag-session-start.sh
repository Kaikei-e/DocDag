#!/bin/sh
# SessionStart hook shim: delegates to `docdag hook claude session-start`.
set -u

if ! command -v docdag >/dev/null 2>&1; then
    root=${CLAUDE_PROJECT_DIR:-$PWD}
    if [ -f "$root/docdag.yaml" ]; then
        echo "docdag: not on PATH, enforcement is OFF"
        exit 0
    fi
    for dir in docs/adr doc/adr docs/decisions docs/ADR adr; do
        if [ -d "$root/$dir" ]; then
            echo "docdag: not on PATH, enforcement is OFF"
            exit 0
        fi
    done
    exit 0
fi

if ! docdag --help </dev/null 2>/dev/null | grep -Eq '^[[:space:]]+hook([[:space:]]|$)'; then
    echo "docdag hook: installed docdag lacks the hook subcommand, enforcement is OFF (please upgrade docdag)" >&2
    exit 0
fi

exec docdag hook claude session-start
