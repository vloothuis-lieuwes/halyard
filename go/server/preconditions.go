package server

import (
	"maps"
	"slices"
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// CheckPreconditions compares the submit's preconditions with the version
// tokens (v) of the subject block on p, the page as the server now builds
// it (spec 7.1, rule 3). It returns nil when they match. Otherwise it
// returns one stale problem per mismatch, in field order; a field that no
// longer has a token counts as changed. Preconditions on a subject that is
// not a block on p give one invalid problem.
//
// This is a first line of defence, not a lock. Another write can land
// between this check and the data source's write, so the data source
// should still compare the tokens and write in one atomic step.
func CheckPreconditions(p *halyard.Page, s *halyard.Submit) []halyard.Problem {
	if len(s.Preconditions) == 0 {
		return nil
	}
	i := slices.IndexFunc(p.Blocks, func(b halyard.Block) bool { return b.ID == s.Subject })
	if i < 0 {
		return []halyard.Problem{{Code: halyard.CodeInvalid, Subject: s.Subject, Detail: "Preconditions need a block subject."}}
	}
	v := p.Blocks[i].V
	var out []halyard.Problem
	for _, f := range slices.Sorted(maps.Keys(s.Preconditions)) {
		if cur, ok := v[f]; !ok || cur != s.Preconditions[f] {
			out = append(out, fieldProblem(halyard.CodeStale, s.Subject, f, "Changed by someone else."))
		}
	}
	return out
}

// RequirePreconditions refuses a submit that lacks a precondition the
// client should have sent: a field in the action's touches for which the
// subject block on p has a token. a is the action Check returned. It
// returns nil when none is missing, else one invalid problem per missing
// field, in field order. Core 2 lets a client omit preconditions, so this
// is opt-in. It does not compare tokens; use CheckPreconditions for that.
func RequirePreconditions(p *halyard.Page, a *halyard.Action, s *halyard.Submit) []halyard.Problem {
	r, err := halyard.NewResolver(p)
	if err != nil {
		return []halyard.Problem{{Code: halyard.CodeInvalid, Detail: "The page is invalid."}}
	}
	var out []halyard.Problem
	for _, f := range slices.Sorted(maps.Keys(r.Preconditions(a, s.Subject))) {
		if _, sent := s.Preconditions[f]; !sent {
			out = append(out, fieldProblem(halyard.CodeInvalid, s.Subject, f, "Missing version for this field."))
		}
	}
	return out
}

func fieldProblem(code, subject, field, detail string) halyard.Problem {
	path := "/fields/" + strings.NewReplacer("~", "~0", "/", "~1").Replace(field)
	return halyard.Problem{Code: code, Path: path, Subject: subject, Detail: detail}
}
