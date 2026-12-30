#!/usr/bin/env bash
set -euo pipefail

log() { echo "[$(date '+%H:%M:%S')] $*"; }

# The run owns its logging output and the exit code which are
# written to /logs, where dwoe reads them without asking the
# container runtime.
exec > >(tee -a /logs/container.log) 2>&1
set +u
tee_pid=$!
set -u

# The exit code is written last, after the output is closed and tee has
# written the log, so the log is complete when dwoe sees the code.
finish() {
    code=$?
    exec >&- 2>&-
    if [ -n "$tee_pid" ]; then
        for _ in $(seq 50); do
            kill -0 "$tee_pid" 2>/dev/null || break
            sleep 0.1
        done
    fi
    echo "$code" > /logs/exit_code
}
trap finish EXIT

# A stop request ends the agent, or the wait between two runs, right away.
child=0
stop() {
    log "Stop requested"
    if [ "$child" -ne 0 ]; then
        kill -TERM "$child" 2>/dev/null || true
        wait "$child" 2>/dev/null || true
    fi
    exit 143
}
trap stop TERM INT

log "Starting workspace ${WORKSPACE_ID}"

# Git setup
cd /workspace
git config --global --add safe.directory /workspace
git config --global init.defaultBranch main
git config --global user.email "${GIT_USER_EMAIL}"
git config --global user.name "${GIT_USER_NAME}"

if [ ! -d ".git" ]; then
    git init
    git add .
    git commit -m "Initial commit" || true
fi

# The agent command comes from dwoe as the container arguments.
# Credentials and endpoints arrive via env.
if [ "$#" -eq 0 ]; then
    log "no agent command given"
    exit 64
fi

# Run the agent. On success (exit 0), the container exits.
# On failure, retry with exponential backoff:
# 16s, 32s, 64s, 128s, 256s, 512s, 1024s (cap ~17 min).
# After DWOE_MAX_ATTEMPTS runs (8 by default) the container
# exits with the code of the last one.

delay=16
max_delay=1024
max_attempts="${DWOE_MAX_ATTEMPTS:-8}"
attempt=0

while true; do
    attempt=$((attempt + 1))
    log "Agent run #${attempt}"

    set +e
    "$@" &
    child=$!
    wait "$child"
    exit_code=$?
    set -e

    if [ $exit_code -eq 0 ]; then
        log "Agent completed successfully (run #${attempt})"
        exit 0
    fi

    if [ "$attempt" -ge "$max_attempts" ]; then
        log "Agent exited with code ${exit_code} — giving up after ${attempt} run(s)"
        exit "$exit_code"
    fi

    log "Agent exited with code ${exit_code} — retrying in ${delay}s (run #${attempt})"
    sleep "$delay" &
    child=$!
    wait "$child" || true
    delay=$((delay * 2))
    if [ $delay -gt $max_delay ]; then
        delay=$max_delay
    fi
done
