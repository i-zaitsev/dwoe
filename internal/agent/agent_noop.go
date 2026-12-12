package agent

// noopScript is the whole agent of the noop provider:
// * it prints the prompt,
// * writes it to a file in the workspace and
// * commits that file.
// NOOP_SLEEP makes it wait that many seconds first.
const noopScript = `set -e
if [ -n "${NOOP_SLEEP:-}" ]; then sleep "$NOOP_SLEEP"; fi
printf 'noop agent: %s\n' "$1"
printf '%s\n' "$1" > NOOP.md
git add NOOP.md
git -c user.name="${GIT_USER_NAME:-noop}" -c user.email="${GIT_USER_EMAIL:-noop@localhost}" \
    -c commit.gpgsign=false -c core.hooksPath=/dev/null \
    commit --quiet --allow-empty -m "noop: record the prompt"
printf 'noop agent: committed NOOP.md\n'
`
