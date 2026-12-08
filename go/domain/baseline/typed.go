package baseline

import "time"

// DateField is a field whose raw value is the calendar date of d, in d's
// own location (spec 17). display is the text every client shows.
func DateField(key, label, display string, d time.Time) Field {
	return Field{Field: key, Label: label, Value: display, Kind: FieldKindDate, Raw: d.Format(time.DateOnly)}
}

// InstantField is a field whose raw value is the point in time t (spec 17).
func InstantField(key, label, display string, t time.Time) Field {
	if t.Year() < 0 || t.Year() > 9999 {
		return Field{Field: key, Label: label, Value: display}
	}
	return Field{Field: key, Label: label, Value: display, Kind: FieldKindInstant, Raw: t.Format(time.RFC3339Nano)}
}

// NumberField is a field whose raw value is the decimal number, such as
// "-12.50" (spec 17). The caller passes a well-formed number.
func NumberField(key, label, display, number string) Field {
	return Field{Field: key, Label: label, Value: display, Kind: FieldKindNumber, Raw: number}
}

// MoneyField is a field whose raw value is amount in currency, such as
// "12.50" and "EUR" (spec 17). The caller passes well-formed values.
func MoneyField(key, label, display, amount, currency string) Field {
	return Field{Field: key, Label: label, Value: display, Kind: FieldKindMoney, Raw: amount, Currency: currency}
}
