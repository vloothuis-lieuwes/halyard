package shell

import (
	"strings"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/domain/action"
)

// MenuOf returns the menu of a screen whose page is p (spec 10.6): the
// page's menu, else the shell's. A menu that breaks the path rules counts
// as absent. It returns "" when the screen has no menu. p and s may be
// nil. Only the page of a screen counts: do not pass a region page or a
// menu page.
func MenuOf(s *halyard.Shell, p *halyard.Page) string {
	if p != nil && halyard.ValidPath(p.Menu) {
		return p.Menu
	}
	if s != nil && halyard.ValidPath(s.Menu) {
		return s.Menu
	}
	return ""
}

// MenuOpen applies the user's activation of a menu entry with path and
// entry action a (spec 10.6, "Choosing an entry"). regions are the current
// screen's entries; task is true when the current entry of the screen
// stack is a task. When a has a region the screen has and task is false,
// it returns the new stacks of every region in regions and true: the
// region stack becomes {path}. Otherwise it returns nil and false, and
// the client opens path as a task when a has intent task, else resets the
// screen stack to {path} (see [MenuStack]). stacks is not changed.
func MenuOpen(regions []halyard.Region, stacks RegionStacks, path string, a *halyard.Action, task bool) (RegionStacks, bool) {
	if task || a == nil || a.Region == "" {
		return nil, false
	}
	return RegionOpen(regions, stacks, "", &halyard.Action{Kind: halyard.KindOpen, Label: a.Label, To: path, Region: a.Region})
}

// MenuStack returns the screen stack after the user chooses a menu entry
// with path and entry action a that opens no region (spec 10.6): with
// intent task, path as a task on stack; otherwise {path}. A path that
// breaks the path rules leaves the stack as it is. stack is not changed.
func MenuStack(stack []halyard.Screen, path string, a *halyard.Action) []halyard.Screen {
	if !halyard.ValidPath(path) {
		return append([]halyard.Screen{}, stack...)
	}
	if a != nil && a.Intent == halyard.IntentTask {
		return Navigate(stack, halyard.Nav{To: path, Intent: halyard.IntentTask}, "")
	}
	return []halyard.Screen{{Path: path}}
}

// CurrentEntry returns the index of the menu entry to mark as current on
// a screen whose anchor has path (spec 10.6), or -1: the first entry whose
// path, without its query, equals path without its query; else the entry
// whose path, without its query, followed by "/" is the longest prefix of
// it, the first on a tie. So an entry "/" is current only on "/". An
// entry whose entry action has a region is never current.
func CurrentEntry(es []action.MenuEntry, path string) int {
	path, _, _ = strings.Cut(path, "?")
	best, bestLen := -1, -1
	for i, e := range es {
		if e.Action != nil && e.Action.Region != "" {
			continue
		}
		p, _, _ := strings.Cut(e.Path, "?")
		if p == path {
			return i
		}
		if strings.HasPrefix(path, p+"/") && len(p) > bestLen {
			best, bestLen = i, len(p)
		}
	}
	return best
}
