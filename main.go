package main

import (
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

const usage = `presume: keep coding agents working past unanswered human decisions,
and know exactly which work to throw away when the answer comes.

  presume init [--base main]                 create the ledger, install the commit-msg hook
  presume open D1 --question "..." --options a,b [--budget 1]
  presume assume D1=a                        this worktree proceeds on an assumed answer
  presume release [D1]                       drop this worktree's claims
  presume status [--json]                    decisions, claims and every branch's state
  presume impact D1=b                        what an answer would invalidate (dry run)
  presume resolve D1=b                       record the answer and print the fallout
  presume check BRANCH [--json]              merge gate: exit 0 READY, 1 SPECULATIVE, 2 INVALIDATED
  presume trailer MSGFILE                    (commit-msg hook) stamp assumptions, refuse dead work
`

func main() {
	if len(os.Args) < 2 {
		fmt.Print(usage)
		os.Exit(64)
	}
	pos, flags := parseArgs(os.Args[2:])
	code, err := run(os.Args[1], pos, flags)
	if err != nil {
		fmt.Fprintln(os.Stderr, "presume:", err)
		if code == 0 {
			code = 1
		}
	}
	os.Exit(code)
}

func parseArgs(args []string) ([]string, map[string]string) {
	var pos []string
	flags := map[string]string{}
	for i := 0; i < len(args); i++ {
		a := args[i]
		if strings.HasPrefix(a, "--") {
			k := strings.TrimPrefix(a, "--")
			if k == "json" {
				flags[k] = "1"
				continue
			}
			if i+1 < len(args) {
				flags[k] = args[i+1]
				i++
			}
			continue
		}
		pos = append(pos, a)
	}
	return pos, flags
}

func need(pos []string, n int, what string) error {
	if len(pos) < n {
		return fmt.Errorf("missing %s", what)
	}
	return nil
}

func splitAnswer(s string) (string, string, error) {
	id, opt, ok := strings.Cut(s, "=")
	if !ok || id == "" || opt == "" {
		return "", "", fmt.Errorf("expected DECISION=OPTION, got %q", s)
	}
	return id, opt, nil
}

func worktree() (top, branch string, err error) {
	if top, err = git("", "rev-parse", "--show-toplevel"); err != nil {
		return
	}
	branch, err = git("", "rev-parse", "--abbrev-ref", "HEAD")
	return
}

func run(cmd string, pos []string, flags map[string]string) (int, error) {
	switch cmd {
	case "init":
		return 0, cmdInit(flags)
	case "open":
		return 0, cmdOpen(pos, flags)
	case "assume":
		return cmdAssume(pos)
	case "release":
		return 0, cmdRelease(pos)
	case "status":
		return 0, cmdStatus(flags)
	case "impact":
		return 0, cmdImpact(pos, false)
	case "resolve":
		return 0, cmdImpact(pos, true)
	case "check":
		return cmdCheck(pos, flags)
	case "trailer":
		return cmdTrailer(pos)
	}
	fmt.Print(usage)
	return 64, nil
}

func cmdInit(flags map[string]string) error {
	base := flags["base"]
	if base == "" {
		base = "main"
	}
	err := withLedger(func(l *Ledger) (bool, error) {
		l.Base = base
		return true, nil
	})
	if err != nil {
		return err
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	common, err := git("", "rev-parse", "--path-format=absolute", "--git-common-dir")
	if err != nil {
		return err
	}
	hook := filepath.Join(common, "hooks", "commit-msg")
	os.MkdirAll(filepath.Dir(hook), 0o755)
	if err := os.WriteFile(hook, []byte("#!/bin/sh\nexec '"+exe+"' trailer \"$1\"\n"), 0o755); err != nil {
		return err
	}
	fmt.Printf("presume: ledger ready (base %s), commit-msg hook installed for every worktree\n", base)
	return nil
}

func cmdOpen(pos []string, flags map[string]string) error {
	if err := need(pos, 1, "decision id"); err != nil {
		return err
	}
	opts := strings.Split(flags["options"], ",")
	if len(opts) < 2 || flags["question"] == "" {
		return fmt.Errorf("open needs --question and at least two --options")
	}
	budget := 1
	if b := flags["budget"]; b != "" {
		fmt.Sscanf(b, "%d", &budget)
	}
	return withLedger(func(l *Ledger) (bool, error) {
		if d := l.decision(pos[0]); d != nil {
			if d.Question == flags["question"] && strings.Join(d.Options, ",") == strings.Join(opts, ",") && d.Budget == budget {
				return false, nil
			}
			return false, fmt.Errorf("decision %s already exists with different content", pos[0])
		}
		l.Decisions = append(l.Decisions, Decision{ID: pos[0], Question: flags["question"], Options: opts, Budget: budget})
		fmt.Printf("opened %s: %s [%s] budget %d\n", pos[0], flags["question"], strings.Join(opts, " | "), budget)
		return true, nil
	})
}

// cmdAssume exit codes: 0 claimed, 3 budget exhausted, 4 decision already resolved
// or the worktree already assumed another option.
func cmdAssume(pos []string) (int, error) {
	if err := need(pos, 1, "DECISION=OPTION"); err != nil {
		return 64, err
	}
	id, opt, err := splitAnswer(pos[0])
	if err != nil {
		return 64, err
	}
	top, branch, err := worktree()
	if err != nil {
		return 1, err
	}
	code := 0
	err = withLedger(func(l *Ledger) (bool, error) {
		d := l.decision(id)
		if d == nil {
			code = 64
			return false, fmt.Errorf("no decision %s", id)
		}
		if !contains(d.Options, opt) {
			code = 64
			return false, fmt.Errorf("%s is not an option of %s (%s)", opt, id, strings.Join(d.Options, ", "))
		}
		if d.Answer != "" {
			code = 4
			return false, fmt.Errorf("%s is already answered: %s. Build on the answer, not an assumption", id, d.Answer)
		}
		var others []string
		for _, c := range l.Claims {
			if c.Decision != id {
				continue
			}
			if c.Worktree == top {
				if c.Option == opt {
					fmt.Printf("already assuming %s=%s here\n", id, opt)
					return false, nil
				}
				code = 4
				return false, fmt.Errorf("this worktree already assumes %s=%s", id, c.Option)
			}
			others = append(others, c.Branch+" ("+c.Option+")")
		}
		if len(others) >= d.Budget {
			code = 3
			return false, fmt.Errorf("speculation budget for %s is %d and is used by %s. Do work that does not depend on %s, or wait for the answer", id, d.Budget, strings.Join(others, ", "), id)
		}
		l.Claims = append(l.Claims, Claim{Decision: id, Option: opt, Worktree: top, Branch: branch})
		fmt.Printf("assuming %s=%s on %s; commits here will carry %s: %s=%s\n", id, opt, branch, trailerKey, id, opt)
		return true, nil
	})
	return code, err
}

func cmdRelease(pos []string) error {
	top, _, err := worktree()
	if err != nil {
		return err
	}
	return withLedger(func(l *Ledger) (bool, error) {
		kept := l.Claims[:0]
		for _, c := range l.Claims {
			if c.Worktree == top && (len(pos) == 0 || c.Decision == pos[0]) {
				continue
			}
			kept = append(kept, c)
		}
		l.Claims = kept
		return true, nil
	})
}

func snapshot() (Ledger, error) {
	var snap Ledger
	err := withLedger(func(l *Ledger) (bool, error) {
		snap = *l
		return false, nil
	})
	if err == nil && snap.Base == "" {
		err = fmt.Errorf("run presume init first")
	}
	return snap, err
}

func verdictFor(base, ref string, ds map[string]Decision) (Verdict, error) {
	as, err := assumptionsIn(base, ref)
	if err != nil {
		return Verdict{}, err
	}
	for i := range as {
		as[i].Via = via(as[i].Commit, ref)
	}
	return Classify(ref, ds, as), nil
}

func allVerdicts(l Ledger, ds map[string]Decision) ([]Verdict, error) {
	var vs []Verdict
	for _, b := range branches(l.Base) {
		v, err := verdictFor(l.Base, b, ds)
		if err != nil {
			return nil, err
		}
		vs = append(vs, v)
	}
	return vs, nil
}

func cmdStatus(flags map[string]string) error {
	l, err := snapshot()
	if err != nil {
		return err
	}
	vs, err := allVerdicts(l, l.decisionMap())
	if err != nil {
		return err
	}
	if flags["json"] != "" {
		b, _ := json.MarshalIndent(map[string]any{"ledger": l, "branches": vs}, "", "  ")
		fmt.Println(string(b))
		return nil
	}
	fmt.Println("DECISIONS")
	for _, d := range l.Decisions {
		state := "OPEN"
		if d.Answer != "" {
			state = "ANSWERED " + d.Answer
		}
		var used []string
		for _, c := range l.Claims {
			if c.Decision == d.ID {
				used = append(used, c.Branch+"="+c.Option)
			}
		}
		fmt.Printf("  %-4s %-14s %s  [%s]  claims %d/%d %s\n", d.ID, state, d.Question, strings.Join(d.Options, "|"), len(used), d.Budget, strings.Join(used, " "))
	}
	fmt.Println("BRANCHES")
	for _, v := range vs {
		fmt.Printf("  %-12s %s%s\n", v.State, v.Branch, reasons(v))
	}
	return nil
}

func describe(a Assumption) string {
	s := "commit " + short(a.Commit) + " assumes " + a.Decision + "=" + a.Option
	if a.Via != "" {
		s += " (inherited from " + a.Via + ")"
	}
	return s
}

func reasons(v Verdict) string {
	var rs []string
	for _, a := range v.Contradicted {
		rs = append(rs, describe(a))
	}
	rs = append(rs, v.Problems...)
	for _, a := range v.Open {
		rs = append(rs, "waits on "+a.Decision+" ("+describe(a)+")")
	}
	if len(rs) == 0 {
		return ""
	}
	return "  " + strings.Join(dedupe(rs), "; ")
}

func dedupe(xs []string) []string {
	seen := map[string]bool{}
	var out []string
	for _, x := range xs {
		if !seen[x] {
			seen[x] = true
			out = append(out, x)
		}
	}
	return out
}

// cmdImpact answers "what would this answer cost?" and, with commit=true,
// records the answer and prints the same fallout as a work list.
func cmdImpact(pos []string, commit bool) error {
	if err := need(pos, 1, "DECISION=OPTION"); err != nil {
		return err
	}
	id, opt, err := splitAnswer(pos[0])
	if err != nil {
		return err
	}
	l, err := snapshot()
	if err != nil {
		return err
	}
	d := l.decision(id)
	if d == nil {
		return fmt.Errorf("no decision %s", id)
	}
	if !contains(d.Options, opt) {
		return fmt.Errorf("%s is not an option of %s", opt, id)
	}
	if d.Answer != "" && d.Answer != opt {
		return fmt.Errorf("%s was already answered %s", id, d.Answer)
	}
	before, err := allVerdicts(l, l.decisionMap())
	if err != nil {
		return err
	}
	hyp := l.decisionMap()
	dd := hyp[id]
	dd.Answer = opt
	hyp[id] = dd
	after, err := allVerdicts(l, hyp)
	if err != nil {
		return err
	}
	if commit {
		err = withLedger(func(cur *Ledger) (bool, error) {
			cd := cur.decision(id)
			if cd.Answer != "" && cd.Answer != opt {
				return false, fmt.Errorf("%s was answered %s concurrently", id, cd.Answer)
			}
			cd.Answer = opt
			cd.ResolvedAt = time.Now().Format(time.RFC3339)
			return true, nil
		})
		if err != nil {
			return err
		}
		fmt.Printf("RESOLVED %s = %s\n", id, opt)
	} else {
		fmt.Printf("IMPACT if %s = %s (dry run, nothing recorded)\n", id, opt)
	}
	var dead, promoted, untouched []string
	for i, v := range after {
		touched := false
		for _, a := range append(append([]Assumption{}, before[i].Open...), before[i].Contradicted...) {
			if a.Decision == id {
				touched = true
			}
		}
		switch {
		case v.State == Invalidated && before[i].State != Invalidated:
			fmt.Printf("  INVALIDATED  %s%s\n", v.Branch, reasons(v))
			dead = append(dead, v.Branch)
		case touched && v.State == Ready:
			promoted = append(promoted, v.Branch)
		case touched:
			fmt.Printf("  STILL %-11s %s%s\n", v.State, v.Branch, reasons(v))
		default:
			untouched = append(untouched, v.Branch)
		}
	}
	if len(promoted) > 0 {
		fmt.Printf("  NOW READY    %s\n", strings.Join(promoted, ", "))
	}
	if len(untouched) > 0 {
		fmt.Printf("  unaffected   %s\n", strings.Join(untouched, ", "))
	}
	baseAs, _ := assumptionsInHistory(l.Base)
	for _, a := range baseAs {
		if a.Decision == id && a.Option != opt {
			fmt.Printf("  ON %s: %s, revert needed\n", l.Base, describe(a))
		}
	}
	if commit && len(dead) > 0 {
		fmt.Printf("  requeue with %s=%s: %s\n", id, opt, strings.Join(dead, ", "))
		fmt.Println("  agents on invalidated branches are refused at their next commit")
	}
	return nil
}

func assumptionsInHistory(ref string) ([]Assumption, error) {
	return assumptionsIn("", ref)
}

func cmdCheck(pos []string, flags map[string]string) (int, error) {
	if err := need(pos, 1, "branch"); err != nil {
		return 64, err
	}
	l, err := snapshot()
	if err != nil {
		return 1, err
	}
	v, err := verdictFor(l.Base, pos[0], l.decisionMap())
	if err != nil {
		return 1, err
	}
	if flags["json"] != "" {
		b, _ := json.MarshalIndent(v, "", "  ")
		fmt.Println(string(b))
	} else {
		fmt.Printf("%s %s%s\n", v.State, v.Branch, reasons(v))
	}
	switch v.State {
	case Speculative:
		return 1, nil
	case Invalidated:
		return 2, nil
	}
	return 0, nil
}

func cmdTrailer(pos []string) (int, error) {
	if err := need(pos, 1, "commit message file"); err != nil {
		return 64, err
	}
	l, err := snapshot()
	if err != nil {
		return 0, nil // not initialised: never block an ordinary commit
	}
	top, _, err := worktree()
	if err != nil {
		return 1, err
	}
	ds := l.decisionMap()
	head, err := verdictFor(l.Base, "HEAD", ds)
	if err != nil {
		return 1, err
	}
	if head.State == Invalidated {
		return 1, fmt.Errorf("commit refused: this branch rests on a decision that was answered differently.%s", reasons(head))
	}
	for _, c := range l.Claims {
		if c.Worktree != top {
			continue
		}
		if d := ds[c.Decision]; d.Answer != "" && d.Answer != c.Option {
			return 1, fmt.Errorf("commit refused: this worktree assumed %s=%s but the answer is %s", c.Decision, c.Option, d.Answer)
		}
		if _, err := git("", "interpret-trailers", "--in-place", "--if-exists", "addIfDifferent", "--trailer", trailerKey+": "+c.Decision+"="+c.Option, pos[0]); err != nil {
			return 1, err
		}
	}
	return 0, nil
}
