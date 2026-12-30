package main

import "testing"

func ds(answers map[string]string) map[string]Decision {
	m := map[string]Decision{
		"D1": {ID: "D1", Options: []string{"soft", "hard"}, Budget: 1},
		"D2": {ID: "D2", Options: []string{"cookie", "jwt"}, Budget: 2},
	}
	for k, v := range answers {
		d := m[k]
		d.Answer = v
		m[k] = d
	}
	return m
}

func TestNoAssumptionsIsReady(t *testing.T) {
	if v := Classify("b", ds(nil), nil); v.State != Ready {
		t.Fatalf("got %s", v.State)
	}
}

func TestOpenAssumptionIsSpeculative(t *testing.T) {
	v := Classify("b", ds(nil), []Assumption{{Commit: "c1", Decision: "D1", Option: "soft"}})
	if v.State != Speculative || len(v.Open) != 1 {
		t.Fatalf("got %+v", v)
	}
}

func TestMatchingAnswerPromotes(t *testing.T) {
	v := Classify("b", ds(map[string]string{"D1": "soft"}), []Assumption{{Commit: "c1", Decision: "D1", Option: "soft"}})
	if v.State != Ready || len(v.Confirmed) != 1 {
		t.Fatalf("got %+v", v)
	}
}

func TestContradictedAnswerInvalidatesEvenWithOtherOpen(t *testing.T) {
	v := Classify("b", ds(map[string]string{"D1": "hard"}), []Assumption{
		{Commit: "c1", Decision: "D1", Option: "soft"},
		{Commit: "c2", Decision: "D2", Option: "jwt"},
	})
	if v.State != Invalidated || len(v.Contradicted) != 1 || len(v.Open) != 1 {
		t.Fatalf("got %+v", v)
	}
}

func TestBothOptionsInOneHistoryIsInvalid(t *testing.T) {
	v := Classify("b", ds(nil), []Assumption{
		{Commit: "c1", Decision: "D1", Option: "soft"},
		{Commit: "c2", Decision: "D1", Option: "hard"},
	})
	if v.State != Invalidated || len(v.Problems) != 1 {
		t.Fatalf("got %+v", v)
	}
}

func TestUnknownDecisionOrOptionIsInvalid(t *testing.T) {
	v := Classify("b", ds(nil), []Assumption{{Commit: "c1", Decision: "D9", Option: "x"}, {Commit: "c2", Decision: "D1", Option: "medium"}})
	if v.State != Invalidated || len(v.Problems) != 2 {
		t.Fatalf("got %+v", v)
	}
}
