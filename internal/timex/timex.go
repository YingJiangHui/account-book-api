package timex

import (
	"strings"
	"time"
)

func Now() time.Time {
	return time.Now().UTC()
}

func Aware(t time.Time) time.Time {
	if t.IsZero() {
		return t
	}
	if t.Location() == time.UTC {
		return t
	}
	return t.UTC()
}

func ParseISO(raw string) (time.Time, error) {
	s := strings.TrimSpace(raw)
	s = strings.Replace(s, "Z", "+00:00", 1)
	layouts := []string{
		time.RFC3339Nano,
		time.RFC3339,
		"2006-01-02T15:04:05.999999999",
		"2006-01-02T15:04:05",
		"2006-01-02 15:04:05",
	}
	var last error
	for _, layout := range layouts {
		t, err := time.Parse(layout, s)
		if err == nil {
			if t.Location() == time.Local && !strings.Contains(s, "+") && !strings.Contains(raw, "Z") {
				return t.UTC(), nil
			}
			return t.UTC(), nil
		}
		last = err
	}
	return time.Time{}, last
}

func FormatISO(t time.Time) string {
	u := t.UTC()
	if u.Nanosecond() == 0 {
		return u.Format("2006-01-02T15:04:05+00:00")
	}
	return strings.TrimRight(strings.TrimRight(u.Format("2006-01-02T15:04:05.000000"), "0"), ".") + "+00:00"
}
