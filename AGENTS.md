# AGENTS.md: Presume

## Goal and claim

Presume lets a fleet of coding agents keep working past decisions only a human can make, without silent guesses. Each guess is a recorded assumption on a named decision. Git ancestry carries it to every branch built on that work. When the human answers, Presume lists exactly which branches are invalidated (directly or through a stacked branch), which become ready, and stops agents from adding commits to dead work.

Claim proven by this repo: on real git worktrees, assumption trailers propagate through stacked branches, `impact` and `resolve` partition branches correctly, the merge gate exit codes follow, the commit hook refuses commits on invalidated branches, and the speculation budget holds under 8 concurrent claimers (flock).

Not proven: that real agents (Claude Code, Codex, Cursor, Hivemind OS) call `presume assume` when they hit an open decision. The demo agents are scripted shell functions. That is a synthetic fixture.

## Real vs stubbed

| Part | Status |
| --- | --- |
| Ledger (decisions, claims) in the git common dir, flock plus temp-file rename | real |
| commit-msg hook adding `Presume-Assumes` trailers, refusing dead work | real git hook |
| Branch classification from `git log base..branch` trailers | real |
| Stacked-branch attribution ("inherited from X") | real, via `git for-each-ref --contains` and `merge-base --is-ancestor` |
| Agents | scripted shell functions in demo.sh (synthetic, no model calls) |
| Detecting assumptions an agent did not declare | not built |

## Data shape

- `Decision{id, question, options[], budget, answer?, resolved_at?}`. Open while `answer` is empty.
- `Claim{decision, option, worktree, branch}`. A worktree's deliberate choice to speculate. Claims count against `budget`. Stacked branches inherit without a claim.
- `Assumption{commit, decision, option, via?}`. Parsed from the `Presume-Assumes: D=opt` trailer on each commit in `base..branch`.
- `Verdict{branch, state, open[], contradicted[], confirmed[], problems[]}`. `state` is READY, SPECULATIVE or INVALIDATED. `Classify` in verdict.go is the pure rule.

The ledger is `$(git rev-parse --git-common-dir)/presume/ledger.json`, shared by all worktrees of the repo. Assumptions live in commits, so they travel with pushes, rebases that keep messages, and PRs.

## Repo map

- `verdict.go`: types and the pure `Classify` rule.
- `verdict_test.go`: unit tests for `Classify`.
- `ledger.go`: ledger types and `withLedger` (flock, atomic write).
- `git.go`: git helpers, trailer parsing, stacked-branch attribution. `PRESUME_BREAK=tip-only` deliberately ignores ancestry.
- `main.go`: CLI (`init open assume release status impact resolve check trailer`).
- `demo.sh`: end-to-end demo with PASS/FAIL checks and `--break`.

## Fresh clone: setup, run, verify

```
git clone https://github.com/ideator-labs/presume && cd presume
go test ./...            # 6 tests pass
./demo.sh                # prints 16 PASS lines, "checks passed: 16, failed: 0", exit 0
./demo.sh --break        # some FAIL lines (inherited assumptions missed), exit 1
```

Use in your own repo: `go build -o ~/bin/presume .`, then in the repo `presume init --base main` and `presume open ...`. Tell agents (in your AGENTS.md) to run `presume status` before starting and `presume assume D=opt` before building on an open decision, and to switch to other work on exit 3.

## Design decisions

- Assumptions are git trailers, not ledger rows. Ancestry then gives inheritance for free, and the record survives the ledger and travels with PRs.
- Claims, not commits, count against the budget. The budget limits how many independent branches bet on an unanswered question ("one working sample before fan-out"). Stacking on a speculative branch is visible in `status` but not budgeted yet.
- Resolution never deletes work. It reports and gates. Reverting or rebasing stays a human or orchestrator decision.
- The hook never blocks commits in a repo without a ledger.
- `impact` exists so the human sees the cost of each answer before giving it.

## Known limits

- Agent cooperation is required. arXiv:2612.46079 shows agents often resolve decisions silently by following repository precedent; Presume does not catch undeclared guesses.
- Squash merges and rebases that rewrite messages drop or keep trailers depending on the tool. Squash on GitHub keeps trailers only if they stay in the squashed message.
- Single machine for claims (the ledger is in the local git common dir). Cloud agents on other machines need a shared ledger (git notes ref or a small server).
- Claims are released only by `presume release`, not by branch deletion.
- No UI; `status --json` is the integration point.
- `impact` is O(branches x commits) git calls; fine for tens of branches, unmeasured beyond that.

## Next steps (in priority order)

1. Harness adapters so assumptions get declared without relying on prompt compliance. Done when a Claude Code hook (PreToolUse on its question tool, or Stop) and a Hivemind OS tool call `presume assume` on a real run, and a recorded session shows the trailer on the agent's commit.
2. Shared ledger for multi-machine fleets, stored as a git ref (`refs/presume/ledger`) with compare-and-swap push. Done when two clones on different hosts race for the last budget slot and exactly one wins.
3. Undeclared-assumption detection: at commit time, ask a model whether the diff resolves any open decision and require a trailer or an explicit "independent" mark. Done when, on the DClarBench-style tasks from arXiv:2612.46079, the detector flags silent resolutions with a reported precision and recall.
4. GitHub integration: a check run from `presume check`, PR labels for SPECULATIVE and INVALIDATED, and `resolve` comments on affected PRs (needs explicit user approval to post). Done when a test repo's PR flips from pending to failed after `resolve`.
5. Durable orchestration: when a claim is refused, park the task as a Workflow Core or graphrun wait-for-event step that resumes on `resolve`. Done when a parked task resumes after a process restart.
6. Budget stacked work too (count descendants), and auto-release claims when the branch is deleted or merged.

## Working rules

- Keep `Classify` pure and covered by tests. Git and ledger I/O stay at the edges.
- Every new behavior gets a PASS/FAIL line in demo.sh, and `--break` must still fail.
- Do not present scripted-agent results as evidence that real agents use the tool.
- Plain prose in docs. No invented numbers.

## Sources

Demand:
- goodvbcode on X, 2026-12-23 PT: "show me the three running tasks that read the old spec. saving the spec revision with each task would let me stop just those three." https://x.com/i/status/2135914258286473386
- Melody Koh on X, 2026-12-28 PT, 28 agents over 63 hours: "agents wasting work on things I hadn't seen yet", "agents stalling while they waited on me", "only the thing that depends on my answer waits". https://x.com/melodykoh/status/2137747739567952312
- Li et al., "When Requirements Leave Choices Open: How Coding Agents Ask, Assume, and Implement", arXiv:2612.46079 (Dec 29, 2026). https://arxiv.org/abs/2612.46079
- Allstacks, "AI Software Factories Run Out of Decisions Before They Run Out of Agents" (Dec 22, 2026). https://www.allstacks.com/blog/ai-software-factories-run-out-of-decisions-before-they-run-out-of-agents
- Sharkly, spec changes mid-task live test (Nov 30, 2026): a running agent finished on the old spec; the stale run had to be stopped by hand. https://sharkly.ai/de/blog/spec-changes-mid-task-ai-agents/
- ONES, documenting unresolved decisions for coding agents (Oct 24, 2026). https://ones.com/blog/how-to-document-unresolved-project-decisions-and-owners-for-ai-coding-agents/

Nearest tools and how Presume differs:
- agent-coherence (https://agent-coherence.dev/, https://github.com/Cohexa-ai/agent-coherence): versioned reads of shared files on one machine; denies a write whose inputs changed. Presume tracks assumed answers to open human decisions in git history and cascades through stacked branches.
- runahead (https://github.com/imhyunho99/runahead): speculates on a single agent's next step in worktrees and lets you pick later. No shared decision ledger, budget, or invalidation of work built on a guess.
- Converge (https://github.com/yosefserkez/converge) and Shepherd (https://github.com/kyashp/shepherd): agent-to-agent assumption collisions at integration time.
- Foremerge (https://foremerge.com/): declared-plan intent conflicts between agents.
- humanlayer and Spec Kit clarify: ask before or during work and block; they do not let work continue on a recorded guess.
