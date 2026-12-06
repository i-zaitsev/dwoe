#!/usr/bin/env bash
set -euo pipefail

log() { echo "[$(date '+%H:%M:%S')] $*"; }

# The run owns its logging output and the exit code which are
# written to /logs, where dwoe reads them without asking the
# container runtime.
exec > >(tee -a /logs/container.log) 2>&1
trap 'echo $? > /logs/exit_code' EXIT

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

delay=16
max_delay=1024
attempt=0

while true; do
    attempt=$((attempt + 1))
    log "Agent run #${attempt}"

    set +e
    "$@"
    exit_code=$?
    set -e

    if [ $exit_code -eq 0 ]; then
        log "Agent completed successfully (run #${attempt})"
        exit 0
    fi

    log "Agent exited with code ${exit_code} — retrying in ${delay}s (run #${attempt})"
    sleep $delay
    delay=$((delay * 2))
    if [ $delay -gt $max_delay ]; then
        delay=$max_delay
    fi
done
