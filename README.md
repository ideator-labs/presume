# Presume

Keep coding agents working past questions only a human can answer, and know exactly which work to throw away when the answer comes.

A fleet of agents hits open product decisions all day ("soft or hard delete?", "cookie or JWT?"). Today each agent either stalls until you reply or guesses silently, and a guess leaves no trace in git. When you finally answer, nobody can say which branches, PRs, or stacked follow-up branches were built on the wrong guess.

Presume makes the guess explicit and cheap to undo:

- `presume open D1 --question ... --options soft,hard --budget 1` registers a decision and how many branches may speculate on it.
- `presume assume D1=soft` lets one worktree keep working on an assumed answer. Over budget, the claim is refused (exit 3) and the agent does independent work instead.
- A commit-msg hook stamps every commit with `Presume-Assumes: D1=soft`. Branches stacked on that work inherit the assumption through git ancestry, with no extra step.
- `presume impact D1=hard` shows what each answer would cost before you give it.
- `presume resolve D1=hard` records the answer and prints which branches are now dead (with the commit that carried the guess and the branch it was inherited from), which are now ready, and what to requeue. The hook refuses further commits on dead work.
- `presume check BRANCH` is a merge gate: exit 0 READY, 1 SPECULATIVE, 2 INVALIDATED.

## Run the demo

Needs Go 1.22+ and git 2.38+ (for `git merge-tree --write-tree`). Linux or macOS (uses flock).

```
git clone https://github.com/ideator-labs/presume && cd presume
go test ./...
./demo.sh          # 16 checks, exit 0
./demo.sh --break  # ignores git ancestry; inherited-assumption checks fail, exit 1
```

The demo's agents are scripted shell functions (a synthetic fixture, no model calls) working in real git worktrees of a throwaway repo. It shows that the mechanism works on real git state. It does not show that real coding agents declare their assumptions reliably; that is the main open question (see AGENTS.md).

## Status

Proof of concept, built 2026-12-30. For design, data shape, limits and next steps, read [AGENTS.md](AGENTS.md).

MIT license.
