package tui

import "time"

// loadDelay is how long a page may load before the app shows that it
// loads. A faster page replaces the one on view with nothing in between
// (spec 10.1, 10.2.4).
var loadDelay = 200 * time.Millisecond

// loadTickMsg makes the screen draw again once a page has loaded for
// loadDelay.
type loadTickMsg struct{}

// answered reports whether pv had its first answer: a page, an error or
// gone.
func (pv *pageView) answered() bool {
	return pv.page != nil || pv.snap.Err != nil || pv.snap.Gone != nil
}

// slow reports whether pv still has no answer after loadDelay.
func (pv *pageView) slow() bool {
	return pv != nil && !pv.answered() && time.Since(pv.opened) >= loadDelay
}

// drawn is the page view drawn for pv: pv once it answered, else the page
// that was on view before it, if any. Keys still go to pv, which has no
// page yet, so they never act on a page the user has not seen.
func drawn(pv *pageView) *pageView {
	if pv != nil && !pv.answered() && pv.held != nil {
		return pv.held
	}
	return pv
}

// hold keeps the page drawn for old on view while pv loads.
func hold(pv, old *pageView) {
	if d := drawn(old); d != nil && d.answered() {
		pv.held = d
	}
}

// loading reports whether the top screen or a region page has loaded for
// longer than loadDelay.
func (m *model) loading() bool {
	if m.top().slow() {
		return true
	}
	for _, rg := range m.regions {
		if rg.pv.slow() {
			return true
		}
	}
	return false
}
