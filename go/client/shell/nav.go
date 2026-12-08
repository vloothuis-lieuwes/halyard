package shell

import halyard "github.com/vloothuis-lieuwes/halyard/go"

// Navigate returns the stack after n, without changing stack (spec 10.1).
// home is the shell's home path. A navigation with a path a client may not
// follow leaves the stack as it is.
func Navigate(stack []halyard.Screen, n halyard.Nav, home string) []halyard.Screen {
	out := append([]halyard.Screen{}, stack...)
	if n.To != "" && !halyard.ValidPath(n.To) || n.Dismiss && n.Until != "" && !halyard.ValidPath(n.Until) {
		return out
	}
	if n.Dismiss {
		out = dismiss(out, n.Until)
		if len(out) == 0 {
			out = append(out, halyard.Screen{Path: home})
		}
	}
	if n.To == "" {
		return out
	}
	last := len(out) - 1
	switch n.Intent {
	case halyard.IntentTask:
		out = append(out, halyard.Screen{Path: n.To, Intent: halyard.IntentTask})
	case halyard.IntentReplace:
		if last < 0 {
			return append(out, halyard.Screen{Path: n.To})
		}
		out[last].Path = n.To
	default:
		if last < 0 || out[last].Path != n.To {
			out = append(out, halyard.Screen{Path: n.To})
		}
	}
	return out
}

func dismiss(s []halyard.Screen, until string) []halyard.Screen {
	if len(s) == 0 {
		return s
	}
	if until == "" {
		return s[:len(s)-1]
	}
	for i := len(s) - 2; i >= 0; i-- {
		if s[i].Path == until {
			return s[:i+1]
		}
	}
	s[len(s)-1] = halyard.Screen{Path: until}
	return s
}

// NavKeys returns the usable navigation keys of a shell, from key to path
// (spec 10.4). A key that is not valid, or that an earlier entry carries,
// is ignored.
func NavKeys(s *halyard.Shell) map[string]string {
	out := map[string]string{}
	if s == nil {
		return out
	}
	for _, n := range s.Nav {
		if _, seen := out[n.Key]; halyard.ValidNavKey(n.Key) && !seen {
			out[n.Key] = n.Path
		}
	}
	return out
}
