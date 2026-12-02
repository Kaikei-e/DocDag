#!/bin/sh
# PreToolUse hook shim: delegates to `docdag hook claude pre-tool-use`.
set -u

if ! command -v docdag >/dev/null 2>&1; then
    exit 0
fi

if ! docdag --help </dev/null 2>/dev/null | grep -Eq '^[[:space:]]+hook([[:space:]]|$)'; then
    echo "docdag hook: installed docdag lacks the hook subcommand, enforcement is OFF (please upgrade docdag)" >&2
    exit 0
fi

exec docdag hook claude pre-tool-use
