package explore

import (
	"context"
	"fmt"
	"strings"

	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// FormProblems checks the stronger UX property that field-specific form
// refusals can be shown at an input. Section 8 permits a page-level fallback.
func FormProblems() Property {
	return Property{Name: "form problems name inputs", Check: checkFormProblems}
}

func checkFormProblems(_ context.Context, e Event) error {
	if e.Outcome == nil || len(e.Outcome.Refused) == 0 {
		return ErrSkip
	}
	for i := range e.Before.Actions {
		a := &e.Before.Actions[i]
		if a.ID != e.Step.Action || !action.IsFormAction(a) {
			continue
		}
		r, err := action.NewResolver(e.Before)
		if err != nil {
			return err
		}
		inputs, _ := r.Form(a.Form)
		paths := map[string]bool{}
		escape := strings.NewReplacer("~", "~0", "/", "~1")
		for _, input := range inputs {
			name := escape.Replace(input.In.Name)
			paths["/values/"+name] = true
			if a.Commit == action.CommitChange {
				paths["/fields/"+name] = true
			}
		}
		checked := false
		for _, problem := range e.Outcome.Refused {
			path := problem.Path
			if !strings.HasPrefix(path, "/values/") && !strings.HasPrefix(path, "/fields/") {
				continue
			}
			if !paths[path] {
				return fmt.Errorf("problem path %q cannot target an input on form %q", path, a.Form)
			}
			checked = true
		}
		if checked {
			return nil
		}
		break
	}
	return ErrSkip
}
