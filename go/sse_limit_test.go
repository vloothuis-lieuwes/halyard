package halyard

import (
	"errors"
	"io"
	"strings"
	"testing"
)

func TestSSEEventLimit(t *testing.T) {
	big := "event: frame\ndata: " + strings.Repeat("x", MaxEvent) + "\n\n"
	if _, err := NewSSEDecoder(strings.NewReader(big)).Next(); !errors.Is(err, ErrEventTooLarge) {
		t.Fatalf("want ErrEventTooLarge, got %v", err)
	}
	// Many events that together exceed the limit are fine.
	ok := strings.Repeat("event: frame\ndata: {\"position\":\"1\",\"reload\":true}\n\n", MaxEvent/40)
	d := NewSSEDecoder(strings.NewReader(ok))
	n := 0
	for {
		_, err := d.Next()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			t.Fatalf("event %d: %v", n, err)
		}
		n++
	}
	if n != MaxEvent/40 {
		t.Fatalf("read %d events", n)
	}
}
