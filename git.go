package main

import (
	"bytes"
	"fmt"
	"os"
	"os/exec"
	"sort"
	"strings"
)

func git(dir string, args ...string) (string, error) {
	cmd := exec.Command("git", args...)
	if dir != "" {
		cmd.Dir = dir
	}
	var out, errb bytes.Buffer
	cmd.Stdout, cmd.Stderr = &out, &errb
	if err := cmd.Run(); err != nil {
		return "", fmt.Errorf("git %s: %v: %s", strings.Join(args, " "), err, strings.TrimSpace(errb.String()))
	}
	return strings.TrimSpace(out.String()), nil
}

func isAncestor(a, b string) bool {
	return exec.Command("git", "merge-base", "--is-ancestor", a, b).Run() == nil
}

func branches(base string) []string {
	out, _ := git("", "for-each-ref", "--format=%(refname:short)", "refs/heads")
	var bs []string
	for _, b := range strings.Split(out, "\n") {
		if b != "" && b != base {
			bs = append(bs, b)
		}
	}
	sort.Strings(bs)
	return bs
}

const trailerKey = "Presume-Assumes"

// assumptionsIn reads Presume-Assumes trailers from every commit in
// base..ref. That range includes commits inherited from a branch this one was
// stacked on, which is how an assumption made by one agent reaches work that
// another agent built on top of it.
func assumptionsIn(base, ref string) ([]Assumption, error) {
	args := []string{"log", "--reverse", "--format=%H%x1f%(trailers:key=" + trailerKey + ",valueonly,separator=%x1e)%x1d"}
	if os.Getenv("PRESUME_BREAK") == "tip-only" {
		// Deliberately wrong: only look at the tip commit, ignoring ancestry.
		args = append(args, "-1", ref)
	} else if base == "" {
		args = append(args, ref)
	} else {
		args = append(args, base+".."+ref)
	}
	out, err := git("", args...)
	if err != nil {
		return nil, err
	}
	var as []Assumption
	for _, rec := range strings.Split(out, "\x1d") {
		rec = strings.TrimSpace(rec)
		if rec == "" {
			continue
		}
		parts := strings.SplitN(rec, "\x1f", 2)
		if len(parts) < 2 {
			continue
		}
		for _, v := range strings.Split(parts[1], "\x1e") {
			v = strings.TrimSpace(v)
			id, opt, ok := strings.Cut(v, "=")
			if !ok {
				continue
			}
			as = append(as, Assumption{Commit: parts[0], Decision: strings.TrimSpace(id), Option: strings.TrimSpace(opt)})
		}
	}
	return as, nil
}

// via names another local branch that already contains the commit and that
// this branch was built on, so a report can say where an assumption came from.
func via(commit, branch string) string {
	out, _ := git("", "for-each-ref", "--contains", commit, "--format=%(refname:short)", "refs/heads")
	var cands []string
	for _, o := range strings.Split(out, "\n") {
		if o != "" && o != branch && isAncestor(o, branch) {
			cands = append(cands, o)
		}
	}
	sort.Strings(cands)
	if len(cands) == 0 {
		return ""
	}
	return cands[0]
}
