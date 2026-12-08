package halyard

import (
	"testing"
	"time"

	"github.com/vloothuis-lieuwes/halyard/go/domain/baseline"
)

// The baseline helpers write raw values that ParseRaw accepts.
func TestTypedFieldHelpers(t *testing.T) {
	at := time.Date(2026, 12, 3, 14, 0, 0, 500, time.FixedZone("", 3600))
	for _, f := range []baseline.Field{
		baseline.DateField("due", "Due", "3 Dec", at),
		baseline.InstantField("at", "At", "14:00", at),
		baseline.InstantField("utc", "UTC", "13:00", at.UTC()),
		baseline.NumberField("n", "N", "-12.5", "-12.5"),
		baseline.MoneyField("cost", "Cost", "€ 12.50", "12.50", "EUR"),
	} {
		if _, ok, err := ParseRaw(f.Kind, f.Raw, f.Currency); !ok || err != nil {
			t.Errorf("%s: %q not accepted: %v", f.Field, f.Raw, err)
		}
	}
}
