#!/usr/bin/env bash
# Presume demo. Scripted agents (synthetic fixture, no model calls) work in real
# git worktrees of a throwaway repo. Every check prints PASS or FAIL.
#   ./demo.sh          all checks must pass (exit 0)
#   ./demo.sh --break  ancestry is ignored (only tip commits are read); checks must fail (exit 1)
set -uo pipefail
ROOT="$(cd "$(dirname "$0")" && pwd)"
if [[ "${1:-}" == "--break" ]]; then
  export PRESUME_BREAK=tip-only
  echo "BREAK MODE: presume reads only each branch's tip commit, so inherited assumptions vanish"
fi
(cd "$ROOT" && go build -o bin/presume .) || { echo "build failed"; exit 1; }
P="$ROOT/bin/presume"
WORK="$(mktemp -d)"
trap 'rm -rf "$WORK"' EXIT
export GIT_AUTHOR_NAME=agent GIT_AUTHOR_EMAIL=agent@example.invalid GIT_COMMITTER_NAME=agent GIT_COMMITTER_EMAIL=agent@example.invalid
pass=0; fail=0
check() { # name, then a command that must succeed
  local name="$1"; shift
  if "$@" >/dev/null 2>&1; then echo "PASS  $name"; pass=$((pass+1)); else echo "FAIL  $name"; fail=$((fail+1)); fi
}
exit_is() { local want="$1"; shift; "$@" >/dev/null 2>&1; [[ $? -eq $want ]]; }
section() { echo; echo "== $*"; }

# A small service repo on main.
R="$WORK/repo"; mkdir -p "$R"; cd "$R"
git init -q -b main
printf 'package accounts\n' > accounts.go
git add . && git commit -qm "accounts service"
$P init --base main
$P open D1 --question "Deleting an account: soft delete or hard delete?" --options soft,hard --budget 1
$P open D2 --question "Sessions: cookie or JWT?" --options cookie,jwt --budget 2

agent() { # worktree, branch, start point
  git -C "$R" worktree add -q -b "$2" "$WORK/$1" "$3"
}
work() { # worktree, file, message
  (cd "$WORK/$1" && echo "// $3" >> "$2" && git add "$2" && git commit -qm "$3")
}

section "Fleet starts while D1 and D2 are unanswered"
agent wt-a task/delete-api main
(cd "$WORK/wt-a" && $P assume D1=soft)
work wt-a delete.go "DELETE /accounts/:id sets deleted_at (soft delete)"
check "agent A's commit carries Presume-Assumes: D1=soft" \
  bash -c "git -C '$WORK/wt-a' log -1 --format=%B | grep -qx 'Presume-Assumes: D1=soft'"

agent wt-d task/purge-job main
check "agent D is refused a second speculation on D1 (budget 1, exit 3)" \
  exit_is 3 bash -c "cd '$WORK/wt-d' && '$P' assume D1=soft"
work wt-d metrics.go "agent D does independent work instead: deletion metrics"

agent wt-b task/delete-ui task/delete-api
work wt-b ui.go "account settings: delete button calls DELETE /accounts/:id"
agent wt-c task/export main
work wt-c export.go "CSV export of accounts"
agent wt-e task/login main
(cd "$WORK/wt-e" && $P assume D2=jwt)
work wt-e auth.go "issue JWT on login"

section "Eight agents race for the last D2 speculation slot"
for i in 1 2 3 4 5 6 7 8; do agent "race$i" "race/$i" main; done
for i in 1 2 3 4 5 6 7 8; do (cd "$WORK/race$i" && $P assume D2=cookie >/dev/null 2>&1; echo $? > "$WORK/race$i.code") & done
wait
won=$(grep -lx 0 "$WORK"/race*.code | wc -l); lost=$(grep -lx 3 "$WORK"/race*.code | wc -l)
echo "claims granted: $won, refused: $lost"
check "exactly one of eight concurrent claims wins the last slot" test "$won" -eq 1 -a "$lost" -eq 7
for i in 1 2 3 4 5 6 7 8; do (cd "$WORK/race$i" && $P release); git -C "$R" worktree remove "$WORK/race$i"; git -C "$R" branch -qD "race/$i"; done

section "presume status"
$P status
check "task/export is READY (exit 0)"                   exit_is 0 $P check task/export
check "task/delete-api is SPECULATIVE on D1 (exit 1)"   exit_is 1 $P check task/delete-api
check "task/delete-ui inherits D1 from the branch below it (exit 1)" exit_is 1 $P check task/delete-ui
check "task/login is SPECULATIVE on D2 (exit 1)"        exit_is 1 $P check task/login
echo "(plain git sees nothing wrong: task/delete-ui merges into main cleanly)"
git -C "$R" merge-tree --write-tree main task/delete-ui >/dev/null && echo "  git merge-tree: clean"

section "The human previews what each answer would cost"
$P impact D1=hard | tee "$WORK/impact-hard"
$P impact D1=soft | tee "$WORK/impact-soft"
check "answer hard would invalidate task/delete-api" grep -q "INVALIDATED  task/delete-api" "$WORK/impact-hard"
check "answer hard would invalidate task/delete-ui, traced to task/delete-api" \
  grep -q "INVALIDATED  task/delete-ui.*inherited from task/delete-api" "$WORK/impact-hard"
check "answer hard leaves independent branches alone" \
  grep -q "unaffected   task/export, task/login, task/purge-job" "$WORK/impact-hard"
check "answer soft would make both deletion branches READY" \
  grep -q "NOW READY    task/delete-api, task/delete-ui" "$WORK/impact-soft"

section "The human answers D1 = hard"
$P resolve D1=hard
check "merge gate now blocks task/delete-ui (exit 2)" exit_is 2 $P check task/delete-ui
check "task/export is still READY"                     exit_is 0 $P check task/export
before=$(git -C "$WORK/wt-b" rev-parse HEAD)
echo "// keep polishing" >> "$WORK/wt-b/ui.go"
(cd "$WORK/wt-b" && git commit -qam "agent B keeps polishing" 2>&1 | sed 's/^/  hook: /')
check "agent B's next commit on dead work is refused by the hook" test "$(git -C "$WORK/wt-b" rev-parse HEAD)" = "$before"
check "agent A cannot re-assume an answered decision (exit 4)" exit_is 4 bash -c "cd '$WORK/wt-a' && '$P' assume D1=soft"

section "The human answers D2 = jwt"
$P resolve D2=jwt
check "task/login is promoted to READY" exit_is 0 $P check task/login

echo
echo "checks passed: $pass, failed: $fail"
[[ $fail -eq 0 ]]
