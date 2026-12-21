package tui

import (
	"context"
	"errors"
	"time"

	h "github.com/vloothuis-lieuwes/halyard/go"
	"github.com/vloothuis-lieuwes/halyard/go/client/session"
)

// RenderSession renders a loaded session without starting a terminal. It
// consumes pending focus as the interactive renderer does and returns the
// selected row ID. The caller retains ownership of the session.
func RenderSession(ctx context.Context, sess *session.Session, r *Renderers, width, height int) (string, string, error) {
	if width <= 0 || height <= 0 || sess == nil {
		return "", "", errors.New("invalid session or dimensions")
	}
	if r == nil {
		r = NewRenderers()
	}
	m := &model{ctx: ctx, r: r, width: width, height: height, shell: &h.Shell{Home: sess.Path()}}
	pv := &pageView{rs: r.forPage(), opened: time.Now(), sess: sess}
	m.stack = []*pageView{pv}
	m.refresh(pv)
	if pv.raw == nil {
		return "", "", errors.New("invalid page")
	}
	selected := ""
	if row, ok := pv.selected(); ok {
		selected = row.id()
	}
	return m.renderPage(pv, width, height), selected, nil
}
