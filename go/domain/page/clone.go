package page

import (
	"encoding/json"
	"fmt"

	halyard "github.com/vloothuis-lieuwes/halyard/go"
)

// Clone returns a deep copy of p.
func Clone(p *halyard.Page) *halyard.Page {
	b, err := json.Marshal(p)
	if err != nil {
		panic(fmt.Sprintf("halyard: clone: %v", err))
	}
	var out halyard.Page
	if err := json.Unmarshal(b, &out); err != nil {
		panic(fmt.Sprintf("halyard: clone: %v", err))
	}
	return &out
}
