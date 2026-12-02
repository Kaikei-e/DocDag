#!/bin/sh
# Antigravity PostInvocation hook shim: delegates to `docdag hook agy post-invocation`.
set -u

if ! command -v docdag >/dev/null 2>&1; then
    echo '{}'
    exit 0
fi

if ! docdag --help </dev/null 2>/dev/null | grep -Eq '^[[:space:]]+hook([[:space:]]|$)'; then
    echo "docdag hook: installed docdag lacks the hook subcommand, enforcement is OFF (please upgrade docdag)" >&2
    echo '{}'
    exit 0
fi

exec docdag hook agy post-invocation
