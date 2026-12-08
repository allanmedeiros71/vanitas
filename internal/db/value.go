package db

import "fmt"

var kindNames = [...]string{
	"text", "integer", "float", "decimal", "bool", "date", "time",
	"timestamp", "json", "uuid", "binary", "other",
}

// String returns the lowercase name of the kind.
func (k Kind) String() string {
	if k < 0 || int(k) >= len(kindNames) {
		return "other"
	}
	return kindNames[k]
}

// Display returns the text shown in a grid cell.
func (v Value) Display() string {
	switch {
	case v.Null:
		return "NULL"
	case v.Bytes != nil:
		return FormatBytes(len(v.Bytes))
	default:
		return v.Text
	}
}

// FormatBytes renders a byte count as <bytes 12 B> or <bytes 1.2 KB>, with 1024 as base.
func FormatBytes(n int) string {
	const unit = 1024
	if n < unit {
		return fmt.Sprintf("<bytes %d B>", n)
	}
	f := float64(n) / unit
	for _, u := range []string{"KB", "MB"} {
		if f < unit {
			return fmt.Sprintf("<bytes %.1f %s>", f, u)
		}
		f /= unit
	}
	return fmt.Sprintf("<bytes %.1f GB>", f)
}
