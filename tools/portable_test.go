// Run from the TUI module so this integration test can use both modules.
package portable_test

import (
	"encoding/json"
	"os"
	"slices"
	"testing"

	"github.com/vloothuis-lieuwes/halyard/go/client/session"
	"github.com/vloothuis-lieuwes/halyard/go/client/tui"
	"github.com/vloothuis-lieuwes/halyard/go/explore"
)

func TestTerminalReplay(t *testing.T) {
	forms := os.Getenv("HALYARD_JOURNEY")
	if forms == "" {
		forms = "../spec/client-journey.json"
	}
	const refusal = "../spec/client-refusal.json"
	for _, path := range []string{forms, refusal, os.Getenv("HALYARD_APP_JOURNEY")} {
		if path == "" {
			continue
		}
		t.Run(path, func(t *testing.T) {
			data, err := os.ReadFile(path)
			if err != nil {
				t.Fatal(err)
			}
			var j explore.Journey
			if err = json.Unmarshal(data, &j); err != nil {
				t.Fatal(err)
			}
			var labels []string
			err = j.Replay(t.Context(), func(e explore.Interaction, s *session.Session) error {
				screen, selected, err := tui.RenderSession(t.Context(), s, nil, 100, 30)
				if err != nil {
					return err
				}
				if path == forms && (selected == "" || screen == "") {
					t.Fatal("missing terminal content or selection")
				}
				if path == refusal {
					labels = append(labels, e.After.Blocks[0].Label)
				}
				return nil
			})
			if err != nil {
				t.Fatal(err)
			}
			if path == refusal && !slices.Equal(labels, []string{"Alpha", "Alpha saved", "Alpha corrected"}) {
				t.Fatal(labels)
			}
		})
	}
}
