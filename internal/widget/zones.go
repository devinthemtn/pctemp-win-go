package widget

import (
	"strings"
	"time"
	"unicode"
)

// MaxZoneLabel is the longest a time zone's label may be, in characters, so
// it fits the smallest shape like the other labels (LOAD, GPU%).
const MaxZoneLabel = 4

// Zone is an extra clock on the mini bar: an IANA time zone such as
// Europe/London, and the short label shown with it.
type Zone struct {
	Name  string `json:"zone"`
	Label string `json:"label"`
}

// ZoneTime is a zone's label and time of day, in minutes since midnight.
type ZoneTime struct {
	Label   string
	Minutes int
}

// DefaultZoneLabel shortens the zone's city: a city of several words to its
// initials, one word to its first three letters. America/New_York gives NY,
// Asia/Tokyo TOK, UTC UTC.
func DefaultZoneLabel(name string) string {
	words := strings.FieldsFunc(name[strings.LastIndex(name, "/")+1:], func(r rune) bool { return r == '_' || r == '-' })
	if len(words) > 1 {
		var b strings.Builder
		for _, w := range words {
			r := []rune(w)
			b.WriteRune(r[0])
		}
		return CleanZoneLabel(b.String())
	}
	if len(words) == 1 {
		return CleanZoneLabel(string([]rune(words[0])[:min(3, len([]rune(words[0])))]))
	}
	return ""
}

// CleanZoneLabel upper-cases a label, drops spaces and control characters
// and cuts it to MaxZoneLabel characters.
func CleanZoneLabel(s string) string {
	var b []rune
	for _, r := range strings.ToUpper(s) {
		if len(b) == MaxZoneLabel {
			break
		}
		if unicode.IsSpace(r) || unicode.IsControl(r) {
			continue
		}
		b = append(b, r)
	}
	return string(b)
}

// CleanZones keeps the zones Go knows, once each, with tidy labels.
func CleanZones(zones []Zone) []Zone {
	var out []Zone
	seen := map[string]bool{}
	for _, z := range zones {
		z.Name = strings.TrimSpace(z.Name)
		if z.Name == "" || seen[z.Name] {
			continue
		}
		if _, err := time.LoadLocation(z.Name); err != nil {
			continue
		}
		seen[z.Name] = true
		z.Label = CleanZoneLabel(z.Label)
		if z.Label == "" {
			z.Label = DefaultZoneLabel(z.Name)
		}
		out = append(out, z)
	}
	return out
}

// ParseZones reads clocks.txt: a zone and its label on each line, separated
// by a tab. Unknown zones and blank lines are skipped.
func ParseZones(text string) []Zone {
	var zones []Zone
	for line := range strings.SplitSeq(text, "\n") {
		name, label, _ := strings.Cut(strings.TrimRight(line, "\r"), "\t")
		zones = append(zones, Zone{Name: name, Label: label})
	}
	return CleanZones(zones)
}

// ZonesString is the clocks.txt form.
func ZonesString(zones []Zone) string {
	var b strings.Builder
	for _, z := range zones {
		b.WriteString(z.Name)
		b.WriteByte('\t')
		b.WriteString(z.Label)
		b.WriteByte('\n')
	}
	return b.String()
}

// ZoneTimes gives each zone's time of day at now.
func ZoneTimes(zones []Zone, now time.Time) []ZoneTime {
	out := make([]ZoneTime, 0, len(zones))
	for _, z := range zones {
		loc, err := time.LoadLocation(z.Name)
		if err != nil {
			continue
		}
		t := now.In(loc)
		out = append(out, ZoneTime{z.Label, t.Hour()*60 + t.Minute()})
	}
	return out
}
