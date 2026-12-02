#!/bin/sh
# Antigravity SessionStart hook shim: delegates to `docdag hook agy session-start`.
set -u

if ! command -v docdag >/dev/null 2>&1; then
    printf '%s\n' '{"injectSteps":[{"systemMessage":{"systemMessage":"docdag: not on PATH, enforcement is OFF"}}]}'
    exit 0
fi

if ! docdag --help </dev/null 2>/dev/null | grep -Eq '^[[:space:]]+hook([[:space:]]|$)'; then
    echo "docdag hook: installed docdag lacks the hook subcommand, enforcement is OFF (please upgrade docdag)" >&2
    echo '{}'
    exit 0
fi

exec docdag hook agy session-start
