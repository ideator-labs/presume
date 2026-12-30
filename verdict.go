package main

import "sort"

// Assumption is one Presume-Assumes trailer found on a commit.
type Assumption struct {
	Commit   string `json:"commit"`
	Decision string `json:"decision"`
	Option   string `json:"option"`
	Via      string `json:"via,omitempty"` // another branch this commit was inherited from
}

type State string

const (
	Ready       State = "READY"
	Speculative State = "SPECULATIVE"
	Invalidated State = "INVALIDATED"
)

// Verdict is what a branch's history says about the decisions it rests on.
type Verdict struct {
	Branch       string       `json:"branch"`
	State        State        `json:"state"`
	Open         []Assumption `json:"open,omitempty"`
	Contradicted []Assumption `json:"contradicted,omitempty"`
	Confirmed    []Assumption `json:"confirmed,omitempty"`
	Problems     []string     `json:"problems,omitempty"`
}

// Classify is the core rule. It is pure: decisions plus the assumptions found
// in a branch's own history (base..branch) decide the state.
func Classify(branch string, decisions map[string]Decision, as []Assumption) Verdict {
	v := Verdict{Branch: branch}
	seen := map[string]string{}
	for _, a := range as {
		d, ok := decisions[a.Decision]
		switch {
		case !ok:
			v.Problems = append(v.Problems, "unknown decision "+a.Decision+" in commit "+short(a.Commit))
			continue
		case !contains(d.Options, a.Option):
			v.Problems = append(v.Problems, "commit "+short(a.Commit)+" assumes "+a.Decision+"="+a.Option+", which is not an option")
			continue
		}
		if prev, ok := seen[a.Decision]; ok && prev != a.Option {
			v.Problems = append(v.Problems, "history assumes both "+a.Decision+"="+prev+" and "+a.Decision+"="+a.Option)
		}
		seen[a.Decision] = a.Option
		switch {
		case d.Answer == "":
			v.Open = append(v.Open, a)
		case d.Answer == a.Option:
			v.Confirmed = append(v.Confirmed, a)
		default:
			v.Contradicted = append(v.Contradicted, a)
		}
	}
	switch {
	case len(v.Contradicted) > 0 || len(v.Problems) > 0:
		v.State = Invalidated
	case len(v.Open) > 0:
		v.State = Speculative
	default:
		v.State = Ready
	}
	sort.Strings(v.Problems)
	return v
}

func contains(xs []string, x string) bool {
	for _, y := range xs {
		if y == x {
			return true
		}
	}
	return false
}

func short(h string) string {
	if len(h) > 8 {
		return h[:8]
	}
	return h
}
