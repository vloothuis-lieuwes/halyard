package server

import "testing"

func woken(ch <-chan struct{}) bool {
	select {
	case <-ch:
		return true
	default:
		return false
	}
}

func TestHubTopics(t *testing.T) {
	var h Hub
	all, c1 := h.Subscribe()
	board, c2 := h.Subscribe("ticket")
	other, c3 := h.Subscribe("bug")
	defer c1()
	defer c2()
	defer c3()

	h.Notify("ticket")
	if !woken(all) || !woken(board) || woken(other) {
		t.Fatal("topic notify woke the wrong streams")
	}
	h.Notify()
	if !woken(all) || !woken(board) || !woken(other) {
		t.Fatal("broadcast did not wake every stream")
	}
	h.Notify("ticket")
	h.Notify("ticket")
	if !woken(board) || woken(board) {
		t.Fatal("wake-ups did not coalesce")
	}
	c3()
	h.Notify("bug")
	if woken(other) {
		t.Fatal("cancelled subscriber woken")
	}
}
