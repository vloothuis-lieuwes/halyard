package explore

import (
	"fmt"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// RoleRule checks the actions available on a page before generation filters.
// Credentials come from Clients[Actor]. A rule never grants permission.
type RoleRule struct {
	Role   string `json:"role"`
	Actor  int    `json:"actor"`
	Path   string `json:"path"`
	Action string `json:"action"`
	Hidden bool   `json:"hidden,omitempty"`
	Result string `json:"result,omitempty"`
}

func (c Config) validateRoles() error {
	for i, v := range c.Roles {
		if v.Actor < 0 || v.Actor >= len(c.Clients) || v.Role == "" || v.Action == "" || !h.ValidPath(v.Path) || v.Hidden && v.Result != "" {
			return fmt.Errorf("invalid role rule %d", i)
		}
	}
	return nil
}

func (r *run) checkRole(actor int, p *h.Page, s *Step) error {
	var available map[string]bool
	for i, v := range r.Roles {
		if actor != v.Actor || v.Path != p.Path {
			continue
		}
		key := v.key(i)
		if s == nil {
			if available == nil {
				res, err := action.NewResolver(p)
				if err != nil {
					return err
				}
				available = map[string]bool{}
				// Inspect offers without sending or accepting any of them.
				inspect := run{Config: Config{Write: true, Confirm: true}}
				for _, o := range inspect.offers(p, res, actor, false) {
					available[o.step.Action] = true
				}
			}
			found := available[v.Action]
			if found == v.Hidden {
				r.report.Failure = "visibility/" + key
				return fmt.Errorf("%s: offered=%t, want %t", key, found, !v.Hidden)
			}
			if v.Result == "" {
				r.report.Coverage.Roles[key]++
			}
		} else if v.Result != "" && s.Action == v.Action {
			if s.Result != v.Result {
				r.report.Failure = "outcome/" + key
				return fmt.Errorf("%s: got %s, want %s", key, s.Result, v.Result)
			}
			r.report.Coverage.Roles[key]++
		}
	}
	return nil
}

func (v RoleRule) key(i int) string { return fmt.Sprintf("%d %s %s %s", i, v.Role, v.Path, v.Action) }
