package halyard

// SideCap is the caps name of a client that shows side pages (spec 10.2).
const SideCap = "side@1"

// SidePath returns the side path of a screen whose page is p (spec 10.2):
// the page's side, else the shell's. It returns "" when there is none or
// when the path breaks the path rules of spec 10.1; the client then shows
// no side page. p and shell may be nil.
func SidePath(p *Page, shell *Shell) string {
	side := ""
	if p != nil {
		side = p.Side
	}
	if side == "" && shell != nil {
		side = shell.Side
	}
	if side == "" || !ValidPath(side) {
		return ""
	}
	return side
}

// SideNavigate returns the stack after navigation n from the side page
// (spec 10.2): a valid to replaces the whole stack with one drill entry;
// intent, dismiss and until have no effect. stack is not changed. Before
// it replaces a stack that holds a form with unsaved edits, the client
// asks the user.
func SideNavigate(stack []Screen, n Nav) []Screen {
	if n.To == "" || !ValidPath(n.To) {
		return append([]Screen{}, stack...)
	}
	return []Screen{{Path: n.To}}
}
