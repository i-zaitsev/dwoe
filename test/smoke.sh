#!/usr/bin/env bash
#
# Smoke test of the dwoe CLI on the example projects, with real agents.
#
# Usage:
#   test/smoke.sh            run the phases and keep the workspaces for inspection
#   test/smoke.sh cleanup    destroy every workspace that the smoke runs created
#
#   SMOKE_JOBS=20 SMOKE_MODEL=haiku test/smoke.sh    fast: all phases at once,
#                                                    on a small model
#
# The agent credentials are read from the .env file in the repository root
# (CLAUDE_CODE_OAUTH_TOKEN or ANTHROPIC_API_KEY, optionally OPENAI_API_KEY).
# Without a readable file, the variables of the environment are used.
# Docker must be running. The examples are copied to a scratch folder and the
# workspaces live in a separate data directory, so neither the repository nor
# ~/.dwoe is touched.
#
# Environment:
#   SMOKE_JOBS   agent phases that run at the same time (default: 1)
#   SMOKE_NETS   Docker networks that the phases may hold at the same time
#                (default: 8). A run with the proxy needs two. Docker has room
#                for about 15 networks by default, other projects included.
#   SMOKE_MODEL  model for all agents, for example "haiku" (default: the model
#                of each example)
#   SMOKE_ONLY   phases to run, for example "live 02 web" (default: all)
#   SMOKE_SKIP   phases to skip, for example "images integration 06"
#   SMOKE_DIR    output folder (default: drafts/smoke)
#   SMOKE_ENV    file with the credentials (default: .env in the repository root)
#   SMOKE_PORT   dashboard port (default: 18080)
#
# Phases, in order: build images integration basics, then the agent phases
# live 01 02 refine 03 05 07 interrupt network 04 06 09, then web.
# The refine phase is part of 02.
#
# Every step writes its output to <out>/steps/PHASE-NN-name.log and one line to
# <out>/steps.tsv (verdict, name, exit code, seconds, log). The created
# workspaces are listed in <out>/ids.tsv (label, id, name).

set -u

ROOT=$(cd "$(dirname "$0")/.." && pwd)
SMOKE_DIR=${SMOKE_DIR:-$ROOT/drafts/smoke}
DATA=$SMOKE_DIR/data
PORT=${SMOKE_PORT:-18080}
JOBS=${SMOKE_JOBS:-1}
NETS=${SMOKE_NETS:-8}
MODEL=${SMOKE_MODEL:-}
BIN=$ROOT/bin/dwoe
NET_OPEN=dwoe-smoke-open

mkdir -p "$SMOKE_DIR"

# --- cleanup mode -----------------------------------------------------------

if [ "${1:-}" = "cleanup" ]; then
    echo "Destroying the smoke workspaces in $DATA"
    "$BIN" --datadir "$DATA" --loglevel error destroy --all --force
    docker network rm "$NET_OPEN" >/dev/null 2>&1
    echo
    echo "Containers and networks still named dwoe-* (expected: none of the smoke runs):"
    docker ps -a --filter name=dwoe- --format '  {{.Names}}\t{{.Status}}'
    docker network ls --filter name=dwoe- --format '  {{.Name}}'
    echo
    "$BIN" --datadir "$DATA" --loglevel error list
    exit 0
fi

# --- helpers ----------------------------------------------------------------

STAMP=$(date +%Y%m%d-%H%M%S)
OUT=$SMOKE_DIR/$STAMP
EX=$OUT/examples

DW=("$BIN" --datadir "$DATA" --logfile "$OUT/dwoe.jsonl" --loglevel info)
FIRE=(fire)
[ -n "$MODEL" ] && FIRE=(fire --model "$MODEL")
PHASE=setup
STEP_N=0
LOG=/dev/null
RC=0
DUR=0

want() {
    case " ${SMOKE_SKIP:-} " in *" $1 "*) return 1 ;; esac
    [ -z "${SMOKE_ONLY:-}" ] && return 0
    case " $SMOKE_ONLY " in *" $1 "*) return 0 ;; esac
    return 1
}

record() { # record VERDICT NAME RC SECONDS LOGFILE
    printf '%s\t%s\t%s\t%s\t%s\n' "$1" "$2" "$3" "$4" "$5" >>"$OUT/steps.tsv"
    printf '  [%s] %-36s rc=%-3s %4ss\n' "$1" "$2" "$3" "$4"
}

# step NAME TIMEOUT ok|fail COMMAND...
# Runs the command with a time limit. A command that is still running at the
# limit is killed and reported as HANG.
step() {
    local name=$1 limit=$2 expect=$3
    shift 3
    STEP_N=$((STEP_N + 1))
    LOG=$(printf '%s/steps/%s-%02d-%s.log' "$OUT" "$PHASE" "$STEP_N" "$name")
    printf '$ %s\n' "$*" >"$LOG"
    local start
    start=$(date +%s)
    "$@" >>"$LOG" 2>&1 &
    local pid=$!
    (
        sleep "$limit" && touch "$LOG.timeout" && kill -TERM "$pid" &&
            sleep 10 && kill -KILL "$pid"
    ) >/dev/null 2>&1 &
    local watcher=$!
    wait "$pid" 2>/dev/null
    RC=$?
    pkill -P "$watcher" 2>/dev/null
    kill "$watcher" 2>/dev/null
    wait "$watcher" 2>/dev/null
    DUR=$(($(date +%s) - start))
    local verdict=PASS
    if [ -e "$LOG.timeout" ]; then
        verdict=HANG
    elif [ "$expect" = ok ] && [ "$RC" -ne 0 ]; then
        verdict=FAIL
    elif [ "$expect" = fail ] && [ "$RC" -eq 0 ]; then
        verdict=FAIL
    fi
    record "$verdict" "$name" "$RC" "$DUR" "$(basename "$LOG")"
    [ "$verdict" = PASS ]
}

# has PATTERN NAME: the log of the last step matches the pattern.
has() {
    if grep -Eq -- "$1" "$LOG"; then
        record PASS "check:$2" 0 0 "$(basename "$LOG")"
    else
        record FAIL "check:$2" 1 0 "$(basename "$LOG")"
    fi
}

# check NAME COMMAND...: the command succeeds. Its output goes to the log of
# the last step.
check() {
    local name=$1
    shift
    if "$@" >>"$LOG" 2>&1; then
        record PASS "check:$name" 0 0 "$(basename "$LOG")"
    else
        record FAIL "check:$name" 1 0 "$(basename "$LOG")"
    fi
}

id_of() { sed -n 's/^- ID: //p' "$1" | head -1; }
name_of() { sed -n 's/^[A-Za-z ]*[wW]orkspace[a-z ]*: //p' "$1" | head -1; }
short() { printf '%s' "$1" | cut -c1-8; }

remember() { # remember LABEL ID NAME
    [ -n "$2" ] || return 0
    printf '%s\t%s\t%s\n' "$1" "$2" "$3" >>"$OUT/ids.tsv"
    printf '      %-12s %s  %s\n' "$1" "$2" "$3"
}

# wait_closed LABEL ID: follows the log until the run closes, then syncs it.
wait_closed() {
    [ -n "$2" ] || return 1
    step "$1-logs-follow" 1500 ok "${DW[@]}" logs -f "$2"
    step "$1-list-before-sync" 30 ok "${DW[@]}" list
    step "$1-sync" 120 ok "${DW[@]}" sync "$2"
    step "$1-status" 30 ok "${DW[@]}" status "$2"
    has '^Status: +completed' "$1-completed"
}

sandbox_gone() { # sandbox_gone SANDBOX
    [ -z "$(docker ps -a --filter "name=dwoe-$1-" --format '{{.Names}}')" ] &&
        [ -z "$(docker network ls --filter "name=dwoe-$1-" --format '{{.Name}}')" ]
}

target_repo() { # target_repo DIR [SOURCE]: a git repository to collect into
    if [ -n "${2:-}" ]; then
        cp -R "$2" "$1"
        rm -rf "$1/.git"
    fi
    git init --quiet --initial-branch main "$1"
    git -C "$1" add .
    git -C "$1" -c user.name=smoke -c user.email=smoke@test.dev -c commit.gpgsign=false \
        commit --quiet --allow-empty -m "initial"
}

batch_ids() { # batch_ids LABEL BATCH_ID
    local file=$DATA/batches/$2.json id
    [ -f "$file" ] || return 0
    for id in $(sed -n 's/.*"workspace_id": *"\([^"]*\)".*/\1/p' "$file"); do
        remember "$1" "$id" "$("${DW[@]}" status "$id" 2>/dev/null | sed -n 's/^Name: *//p')"
    done
}

load_env() {
    local line key val
    local file=${SMOKE_ENV:-$ROOT/.env}
    if [ ! -r "$file" ] || [ ! -f "$file" ]; then
        echo "  cannot read $file, using the credentials of the environment"
        return 0
    fi
    while IFS= read -r line || [ -n "$line" ]; do
        line=${line#export }
        case "$line" in '' | \#*) continue ;; esac
        case "$line" in *=*) ;; *) continue ;; esac
        key=${line%%=*}
        val=${line#*=}
        val=${val%\"}
        val=${val#\"}
        val=${val%\'}
        val=${val#\'}
        export "$key=$val"
    done <"$file"
}

# --- agent phases -------------------------------------------------------------

# A run that stays alive: reads, refusals, isolation, stop and restart.
p_live() {
    cd "$EX/01-fire-quickstart" || return 1
    step live-fire 180 ok "${DW[@]}" --taskname smoke-live "${FIRE[@]}" --repo ./src \
        --do 'Run this exact bash command and wait until it ends, however long it takes: for i in $(seq 120); do sleep 5; done. Then say ok.'
    local id name sb
    id=$(id_of "$LOG")
    name=$(name_of "$LOG")
    sb="$name-$(short "$id")"
    remember live "$id" "$name"
    [ "$RC" -eq 0 ] && [ -n "$id" ] || return 1
    sleep 5

    step live-list 30 ok "${DW[@]}" list
    has "$name .*running" live-listed-running
    step live-status 30 ok "${DW[@]}" status "$id"
    has '^Status: +running' live-status-running
    step live-status-by-name 30 ok "${DW[@]}" status "$name"
    step live-status-by-prefix 30 ok "${DW[@]}" status "$(short "$id")"
    step live-inspect 30 ok "${DW[@]}" inspect "$id"
    has "^Sandbox: +$sb" live-inspect-sandbox
    step live-inspect-desc 30 ok "${DW[@]}" inspect -desc "$id"
    step live-logs 30 ok "${DW[@]}" logs "$id"
    has 'Agent run #1' live-log-has-agent-run

    target_repo "$OUT/target-live"
    step live-collect-declined 60 fail "${DW[@]}" collect --repo "$OUT/target-live" --branch smoke/live "$id"
    has 'still running' live-collect-says-running
    step live-patches-declined 60 fail "${DW[@]}" patches --dir "$OUT/patches/live" "$id"
    step live-refine-declined 60 fail "${DW[@]}" refine --do "more" "$id"
    has 'still running' live-refine-says-running
    step live-destroy-declined 60 fail "${DW[@]}" destroy "$id"
    step live-start-declined 60 fail "${DW[@]}" start "$id"
    step live-sync-keeps-running 60 ok "${DW[@]}" sync "$id"
    has ': running' live-sync-says-running

    local net="dwoe-$sb-net" proxy="http://dwoe-$sb-proxy:3128"
    local curl=(docker run --rm --network "$net" --entrypoint curl dwoe-agent:latest -sS -o /dev/null)
    step iso-network-internal 30 ok docker network inspect -f '{{.Internal}}' "$net"
    has '^true$' iso-agent-network-is-internal
    step iso-proxy-allows-api 60 ok "${curl[@]}" --max-time 20 -x "$proxy" -w '%{http_code}\n' https://api.anthropic.com
    step iso-proxy-denies-other 60 fail "${curl[@]}" --max-time 20 -x "$proxy" https://example.com
    step iso-proxy-denies-port 60 fail "${curl[@]}" --max-time 20 -x "$proxy" https://api.anthropic.com:8443
    step iso-direct-blocked 60 fail "${curl[@]}" --max-time 10 --noproxy '*' https://example.com

    step live-stop 90 ok "${DW[@]}" stop "$id"
    if [ "$DUR" -le 20 ]; then
        record PASS check:live-stop-is-quick 0 "$DUR" "$(basename "$LOG")"
    else
        record FAIL check:live-stop-is-quick 1 "$DUR" "$(basename "$LOG")"
    fi
    step live-status-stopped 30 ok "${DW[@]}" status "$id"
    has '^Status: +stopped' live-is-stopped
    has 'stopped by user' live-exit-says-stopped
    step live-logs-stopped 30 ok "${DW[@]}" logs "$id"
    has 'Stop requested' live-log-has-the-stop
    step live-stop-again 60 ok "${DW[@]}" stop "$id"
    step live-sync-keeps-stopped 60 ok "${DW[@]}" sync "$id"
    has ': stopped' live-sync-says-stopped

    step live-start-again 180 ok "${DW[@]}" start "$id"
    sleep 5
    step live-status-running-again 30 ok "${DW[@]}" status "$id"
    has '^Status: +running' live-runs-again
    step live-destroy-force 120 ok "${DW[@]}" destroy --force "$id"
    step live-status-gone 30 fail "${DW[@]}" status "$id"
    check live-sandbox-removed sandbox_gone "$sb"
}

# 01: fire with a work file, detached; follow, sync, patches, collect.
p_01() {
    cd "$EX/01-fire-quickstart" || return 1
    step 01-fire 180 ok "${DW[@]}" "${FIRE[@]}" --repo ./src --work task.md
    local id
    id=$(id_of "$LOG")
    remember 01-fire "$id" "$(name_of "$LOG")"
    [ "$RC" -eq 0 ] && [ -n "$id" ] || return 1
    wait_closed 01 "$id"
    step 01-logs 30 ok "${DW[@]}" logs "$id"
    has 'Agent completed successfully' 01-log-is-complete
    step 01-patches 60 ok "${DW[@]}" patches --dir "$OUT/patches/01" "$id"
    target_repo "$OUT/target-01"
    step 01-collect 120 ok "${DW[@]}" collect --repo "$OUT/target-01" --branch smoke/01 "$id"
}

# 02: attached run, patches, collect; then a refine of that run.
p_02() {
    cd "$EX/02-single-task" || return 1
    step 02-run-attached 1500 ok "${DW[@]}" run task.yaml
    has 'completed \(exit code 0\)' 02-reports-completed
    local id name
    id=$(id_of "$LOG")
    name=$(name_of "$LOG")
    remember 02-single "$id" "$name"
    [ "$RC" -eq 0 ] && [ -n "$id" ] || return 1
    step 02-status 30 ok "${DW[@]}" status "$id"
    has '^Status: +completed' 02-completed
    check 02-sandbox-removed sandbox_gone "$name-$(short "$id")"
    step 02-patches 60 ok "${DW[@]}" patches --dir "$OUT/patches/02" "$id"
    target_repo "$OUT/target-02" "$EX/02-single-task/repo"
    step 02-collect 120 ok "${DW[@]}" collect --repo "$OUT/target-02" --branch smoke/02 "$id"
    step 02-collect-branch-exists 60 fail "${DW[@]}" collect --repo "$OUT/target-02" --branch smoke/02 "$id"
    step 02-collected-log 30 ok git -C "$OUT/target-02" log --oneline smoke/02

    want refine || return 0
    printf 'Add a short comment above the main function that says what the program prints. Commit the change.\n' >"$OUT/refine.md"
    step refine 180 ok "${DW[@]}" refine --work "$OUT/refine.md" -D "$id"
    local child child_name
    child=$(id_of "$LOG")
    child_name=$(name_of "$LOG")
    remember refine "$child" "$child_name"
    [ "$RC" -eq 0 ] && [ -n "$child" ] || return 1
    step refine-inspect 30 ok "${DW[@]}" inspect "$child"
    has "^Parent: +$id" refine-has-parent
    step refine-status-by-name 30 ok "${DW[@]}" status "$child_name"
    has "^ID: +$child" refine-name-finds-the-running-child
    wait_closed refine "$child"
    step refine-patches 60 ok "${DW[@]}" patches --dir "$OUT/patches/refine" "$child"
}

# 03: run --detach with another image.
p_03() {
    cd "$EX/03-python-task" || return 1
    step 03-run-detach 180 ok "${DW[@]}" run --detach task.yaml
    local id
    id=$(id_of "$LOG")
    remember 03-python "$id" "$(name_of "$LOG")"
    [ "$RC" -eq 0 ] && [ -n "$id" ] || return 1
    wait_closed 03 "$id"
}

# 04: a batch of three, then patches and collect for the batch.
p_04() {
    cd "$EX/04-batch-parallel" || return 1
    step 04-batch 2400 ok "${DW[@]}" batch .
    has 'Summary: 3 total, 3 completed, 0 failed' 04-all-completed
    local batch
    batch=$(sed -n 's/^Batch ID: //p' "$LOG" | head -1)
    echo "      batch        $batch"
    [ -n "$batch" ] || return 1
    batch_ids 04-batch "$batch"
    step 04-patches-batch 120 ok "${DW[@]}" patches --batch "$batch" --dir "$OUT/patches/04"
    step 04-collect-batch 180 ok "${DW[@]}" collect --batch "$batch"
    step 04-branches 30 ok git -C "$EX/04-batch-parallel/repo" branch --list
}

# 05: run -d, then patches of one run.
p_05() {
    cd "$EX/05-collect-patches" || return 1
    step 05-run-detach 180 ok "${DW[@]}" run -d task.yaml
    local id
    id=$(id_of "$LOG")
    remember 05-patches "$id" "$(name_of "$LOG")"
    [ "$RC" -eq 0 ] && [ -n "$id" ] || return 1
    wait_closed 05 "$id"
    step 05-patches 60 ok "${DW[@]}" patches --dir "$OUT/patches/05" "$id"
    has 'Exported [0-9]+ patch' 05-exported-patches
}

# 06: a batch of two, patches, a merge agent added to the batch, collect.
p_06() {
    cd "$EX/06-batch-and-merge" || return 1
    step 06-batch 2400 ok "${DW[@]}" batch .
    has 'Summary: 2 total, 2 completed, 0 failed' 06-all-completed
    local batch id
    batch=$(sed -n 's/^Batch ID: //p' "$LOG" | head -1)
    echo "      batch        $batch"
    [ -n "$batch" ] || return 1
    batch_ids 06-batch "$batch"
    step 06-patches-batch 120 ok "${DW[@]}" patches --batch "$batch" --dir ./patches
    cp -R ./patches ./repo/patches
    step 06-fire-merge 180 ok "${DW[@]}" "${FIRE[@]}" --repo ./repo --batch "$batch" \
        --do "Apply the git patches from the patches/ directory. Resolve any conflicts. Run go test ./... to verify everything works together. Commit the merged result."
    id=$(id_of "$LOG")
    remember 06-merge "$id" "$(name_of "$LOG")"
    [ "$RC" -eq 0 ] && [ -n "$id" ] || return 1
    wait_closed 06-merge "$id"
    step 06-collect-merged 120 ok "${DW[@]}" collect --repo ./repo --branch merged "$id"
    step 06-batch-record 30 ok cat "$DATA/batches/$batch.json"
}

# 07: create and start, without the proxy.
p_07() {
    cd "$EX/07-custom-prompt" || return 1
    step 07-create 120 ok "${DW[@]}" create task.yaml
    local id name
    id=$(id_of "$LOG")
    name=$(name_of "$LOG")
    remember 07-custom "$id" "$name"
    [ -n "$id" ] || return 1
    step 07-status-pending 30 ok "${DW[@]}" status "$id"
    has '^Status: +pending' 07-is-pending
    step 07-logs-before-start 30 fail "${DW[@]}" logs "$id"
    step 07-start 180 ok "${DW[@]}" start "$id" || return 1
    wait_closed 07 "$id"
}

# Ctrl-C on an attached run stops it and removes its sandbox.
p_interrupt() {
    cd "$EX/07-custom-prompt" || return 1
    STEP_N=$((STEP_N + 1))
    LOG=$(printf '%s/steps/%s-%02d-interrupt-run.log' "$OUT" "$PHASE" "$STEP_N")
    "${DW[@]}" run --name smoke-interrupt task.yaml >"$LOG" 2>&1 &
    local pid=$!
    for _ in $(seq 120); do
        grep -q 'Agent run #1' "$LOG" && break
        kill -0 "$pid" 2>/dev/null || break
        sleep 0.5
    done
    sleep 2
    local start
    start=$(date +%s)
    kill -INT "$pid" 2>/dev/null
    (sleep 90 && touch "$LOG.timeout" && kill -KILL "$pid") >/dev/null 2>&1 &
    local watcher=$!
    wait "$pid" 2>/dev/null
    RC=$?
    pkill -P "$watcher" 2>/dev/null
    kill "$watcher" 2>/dev/null
    wait "$watcher" 2>/dev/null
    DUR=$(($(date +%s) - start))
    if [ -e "$LOG.timeout" ]; then
        record HANG interrupt-run "$RC" "$DUR" "$(basename "$LOG")"
    else
        record PASS interrupt-run "$RC" "$DUR" "$(basename "$LOG")"
    fi
    has 'Interrupted. Stopping workspace' interrupt-was-handled
    local id
    id=$(id_of "$LOG")
    remember interrupt "$id" smoke-interrupt
    [ -n "$id" ] || return 1
    step interrupt-status 30 ok "${DW[@]}" status "$id"
    has '^Status: +stopped' interrupt-is-stopped
    check interrupt-sandbox-removed sandbox_gone "smoke-interrupt-$(short "$id")"
}

# 09: the codex provider, only with an OpenAI key.
p_09() {
    [ -n "${OPENAI_API_KEY:-}${CODEX_API_KEY:-}" ] || return 0
    cd "$EX/09-codex" || return 1
    step 09-run-attached 1500 ok "${DW[@]}" run task.yaml
    remember 09-codex "$(id_of "$LOG")" "$(name_of "$LOG")"
}

# A filtered run refuses a network that has a route outside.
p_network() {
    docker network rm "$NET_OPEN" >/dev/null 2>&1
    docker network create "$NET_OPEN" >/dev/null
    mkdir -p "$OUT/net-task"
    cp -R "$EX/02-single-task/repo" "$OUT/net-task/repo"
    cat >"$OUT/net-task/task.yaml" <<EOF
name: smoke-open-net
source:
  local_path: ./repo
agent:
  image: dwoe-agent:go
  task_prompt: say ok
network:
  name: $NET_OPEN
EOF
    step network-create 120 ok "${DW[@]}" create "$OUT/net-task/task.yaml"
    local id
    id=$(id_of "$LOG")
    remember network "$id" "$(name_of "$LOG")"
    if [ -z "$id" ]; then
        docker network rm "$NET_OPEN" >/dev/null 2>&1
        return 1
    fi
    step network-start-refused 120 fail "${DW[@]}" start "$id"
    has 'not internal' network-says-why
    step network-status 30 ok "${DW[@]}" status "$id"
    has '^Status: +pending' network-run-stays-pending
    check network-nothing-left sandbox_gone "smoke-open-net-$(short "$id")"
    step network-destroy 60 ok "${DW[@]}" destroy "$id"
    docker network rm "$NET_OPEN" >/dev/null 2>&1
}

# held: sets HELD to the networks reserved by the phases that still run.
RUNNING=""
HELD=0
held() {
    local item alive=""
    HELD=0
    for item in $RUNNING; do
        if kill -0 "${item%%:*}" 2>/dev/null; then
            HELD=$((HELD + ${item##*:}))
            alive="$alive $item"
        fi
    done
    RUNNING=$alive
}

# launch PHASE NETWORKS: runs the phase, which needs that many Docker networks
# at its peak. With SMOKE_JOBS above one the phase runs in the background, once
# fewer than SMOKE_JOBS phases run and the networks fit into SMOKE_NETS.
launch() {
    want "$1" || return 0
    if [ "$JOBS" -le 1 ]; then
        echo "== $1"
        PHASE=$1
        STEP_N=0
        "p_$1"
        return 0
    fi
    while :; do
        held
        if [ "$HELD" -eq 0 ]; then
            break
        fi
        if [ "$(echo $RUNNING | wc -w)" -lt "$JOBS" ] && [ $((HELD + $2)) -le "$NETS" ]; then
            break
        fi
        sleep 1
    done
    echo "== $1"
    (
        PHASE=$1
        STEP_N=0
        "p_$1"
    ) &
    RUNNING="$RUNNING $!:$2"
}

# --- setup ------------------------------------------------------------------

echo "Smoke run $STAMP"
echo "  output: $OUT"
echo "  data:   $DATA"
echo "  jobs:   $JOBS (at most $NETS Docker networks at once)"
[ -n "$MODEL" ] && echo "  model:  $MODEL"

load_env
if [ -z "${CLAUDE_CODE_OAUTH_TOKEN:-}" ] && [ -z "${ANTHROPIC_API_KEY:-}" ]; then
    echo "no agent credentials: neither CLAUDE_CODE_OAUTH_TOKEN nor ANTHROPIC_API_KEY is set"
    echo "in the .env file or in the environment. If the file exists, the shell that runs"
    echo "this script is not allowed to read it: run the script from your own terminal."
    exit 1
fi
for key in CLAUDE_CODE_OAUTH_TOKEN ANTHROPIC_API_KEY OPENAI_API_KEY CODEX_API_KEY; do
    eval "val=\${$key:-}"
    [ -n "$val" ] && echo "  credential: $key is set"
done
if ! docker info >/dev/null 2>&1; then
    echo "Docker is not running, or this shell is not allowed to reach it"
    exit 1
fi

mkdir -p "$OUT/steps" "$OUT/web" "$OUT/patches"
rm -f "$SMOKE_DIR/latest"
ln -s "$STAMP" "$SMOKE_DIR/latest"

cd "$ROOT" || exit 1

if want build; then
    echo "== build"
    step build 600 ok make build || exit 1
fi
if want images; then
    echo "== images"
    step images 3600 ok make images || exit 1
fi
if want integration; then
    echo "== integration tests"
    step integration-test 900 ok make integration-test
fi

# The examples run from a copy, with a limit on the agent retries so that a
# failing agent ends the run instead of repeating it, and with the model of
# SMOKE_MODEL if it is set.
cp -R "$ROOT/examples" "$EX"
mkdir -p "$EX/01-fire-quickstart/src"
find "$EX" -name '*.yaml' -exec sed -i.bak 's/^  env_vars:$/  env_vars:\
    DWOE_MAX_ATTEMPTS: "2"/' {} \;
if [ -n "$MODEL" ]; then
    find "$EX" -name '*.yaml' -not -path '*/09-codex/*' -exec sed -i.bak "s/^  model: .*/  model: $MODEL/" {} \;
fi
find "$EX" -name '*.bak' -delete

if want basics; then
    echo "== basics"
    PHASE=basics
    step version 30 ok "${DW[@]}" version
    step help 30 ok "${DW[@]}" help
    has 'Commands:' help-lists-commands
    step list 30 ok "${DW[@]}" list
    step list-json 30 ok "${DW[@]}" list --format json
    step sync-all 60 ok "${DW[@]}" sync
    step status-unknown 30 fail "${DW[@]}" status no-such-workspace
    step unknown-command 30 fail "${DW[@]}" bogus
    step run-missing-file 30 fail "${DW[@]}" run "$EX/missing.yaml"
fi

# --- agent phases -------------------------------------------------------------

launch live 2
launch 01 2
launch 02 2
launch 03 2
launch 05 2
launch 07 1
launch interrupt 1
launch network 1
launch 04 6
launch 06 4
launch 09 2
wait
cd "$ROOT" || exit 1
PHASE=web
STEP_N=0

# --- dashboard -----------------------------------------------------------------------

state_sum() { # checksum of the state file, or "none"
    if [ -f "$DATA/state.json" ]; then cksum <"$DATA/state.json"; else echo none; fi
}

fetch() { # fetch NAME EXPECTED_CODE PATH [MAX_TIME]
    local code
    code=$(curl -sS -m "${4:-15}" -o "$OUT/web/$1" -w '%{http_code}' "http://127.0.0.1:$PORT$3" 2>>"$OUT/web/curl-errors.log")
    local rc=$?
    local verdict=PASS
    [ "$rc" -eq 28 ] && verdict=HANG
    [ "$rc" -ne 0 ] && [ "$rc" -ne 28 ] && verdict=FAIL
    [ "$code" != "$2" ] && [ "$verdict" = PASS ] && verdict=FAIL
    record "$verdict" "web:$3" "$code" 0 "web/$1"
}

if want web; then
    echo "== web dashboard"
    "${DW[@]}" web --port "$PORT" >"$OUT/web/server.log" 2>&1 &
    WEB_PID=$!
    for _ in $(seq 50); do
        curl -s -o /dev/null "http://127.0.0.1:$PORT/api/v1/healthcheck" && break
        sleep 0.2
    done
    STATE_BEFORE=$(state_sum)
    fetch healthcheck.json 200 /api/v1/healthcheck
    fetch index.html 200 /
    fetch batches.html 200 /batches
    fetch api-workspaces.json 200 /api/v1/workspaces
    fetch api-batches.json 200 /api/v1/batches
    fetch theme.txt 303 /theme
    fetch missing-page.html 404 /no-such-page
    fetch missing-workspace.html 404 /workspaces/no-such-id
    fetch missing-api.json 404 /api/v1/workspaces/no-such-id
    for file in "$DATA"/batches/*.json; do
        [ -f "$file" ] || continue
        batch=$(basename "$file" .json)
        fetch "batch-$batch.html" 200 "/batches/$batch"
        fetch "api-batch-$batch.json" 200 "/api/v1/batches/$batch"
    done
    if [ -f "$OUT/ids.tsv" ]; then
        while IFS=$(printf '\t') read -r label id _; do
            [ -n "$id" ] || continue
            status=$("${DW[@]}" status "$id" 2>/dev/null | sed -n 's/^Status: *//p')
            [ -n "$status" ] || continue
            logs=200
            [ "$status" = pending ] && logs=404
            fetch "$label-$id-page.html" 200 "/workspaces/$id"
            fetch "$label-$id-info.html" 200 "/workspaces/$id/info"
            fetch "$label-$id-diff.html" 200 "/workspaces/$id/diff"
            fetch "$label-$id-logs.html" "$logs" "/workspaces/$id/logs"
            fetch "$label-$id-stream.html" 200 "/workspaces/$id/logs/stream"
            fetch "$label-$id-api.json" 200 "/api/v1/workspaces/$id"
            fetch "$label-$id-api-diff.json" 200 "/api/v1/workspaces/$id/diff"
            fetch "$label-$id-api-logs.json" "$logs" "/api/v1/workspaces/$id/logs"
            fetch "$label-$id-api-stream.txt" 200 "/api/v1/workspaces/$id/logs/stream" 20
        done <"$OUT/ids.tsv"
    fi
    if [ "$(state_sum)" = "$STATE_BEFORE" ]; then
        record PASS check:web-does-not-write-state 0 0 web/server.log
    else
        record FAIL check:web-does-not-write-state 1 0 web/server.log
    fi
    kill -TERM "$WEB_PID" 2>/dev/null
    (sleep 15 && touch "$OUT/web/server.timeout" && kill -KILL "$WEB_PID") >/dev/null 2>&1 &
    WATCH_WEB=$!
    wait "$WEB_PID" 2>/dev/null
    pkill -P "$WATCH_WEB" 2>/dev/null
    kill "$WATCH_WEB" 2>/dev/null
    wait "$WATCH_WEB" 2>/dev/null
    if [ -e "$OUT/web/server.timeout" ]; then
        record HANG check:web-stops-on-term 1 15 web/server.log
    else
        record PASS check:web-stops-on-term 0 0 web/server.log
    fi
fi

# --- summary ---------------------------------------------------------------------------

"${DW[@]}" list >"$OUT/list.txt" 2>&1
"${DW[@]}" list --format json >"$OUT/list.json" 2>&1
docker ps -a --filter name=dwoe- --format '{{.Names}}\t{{.Status}}' >"$OUT/docker-ps.txt" 2>&1
docker network ls --filter name=dwoe- --format '{{.Name}}' >"$OUT/docker-networks.txt" 2>&1

echo
echo "== workspaces"
cat "$OUT/list.txt"
echo
echo "== created ids (label, id, name)"
[ -f "$OUT/ids.tsv" ] && cat "$OUT/ids.tsv"
echo
echo "== containers and networks left"
cat "$OUT/docker-ps.txt" "$OUT/docker-networks.txt"
echo
echo "== result"
total=$(wc -l <"$OUT/steps.tsv" | tr -d ' ')
bad=$(grep -cv '^PASS' "$OUT/steps.tsv")
echo "  $total steps and checks, $bad not passed"
grep -v '^PASS' "$OUT/steps.tsv" | sed 's/^/  /'
echo
echo "Output: $OUT"
echo "Workspaces are kept for inspection. Remove them with: test/smoke.sh cleanup"
[ "$bad" -eq 0 ]
