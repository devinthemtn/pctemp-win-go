package widget

import (
	"reflect"
	"testing"
	"time"
)

func TestDefaultZoneLabel(t *testing.T) {
	for name, want := range map[string]string{
		"America/New_York":               "NY",
		"Asia/Tokyo":                     "TOK",
		"UTC":                            "UTC",
		"Europe/Oslo":                    "OSL",
		"America/Argentina/Buenos_Aires": "BA",
		"America/Port-au-Prince":         "PAP",
	} {
		if got := DefaultZoneLabel(name); got != want {
			t.Errorf("%s: %q, want %q", name, got, want)
		}
	}
	if got := CleanZoneLabel(" ny c\tlong"); got != "NYCL" {
		t.Errorf("clean: %q", got)
	}
}

func TestZonesFile(t *testing.T) {
	text := "Europe/London\tLON\r\n\nNot/AZone\tBAD\nAsia/Tokyo\t\nEurope/London\tDUP\nUTC\ttoolong\n"
	want := []Zone{{"Europe/London", "LON"}, {"Asia/Tokyo", "TOK"}, {"UTC", "TOOL"}}
	got := ParseZones(text)
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("%v", got)
	}
	if again := ParseZones(ZonesString(got)); !reflect.DeepEqual(again, want) {
		t.Errorf("round trip: %v", again)
	}
	if ParseZones("") != nil {
		t.Error("empty file")
	}
}

func TestZoneTimesFollowDST(t *testing.T) {
	zones := []Zone{{"America/New_York", "NYC"}, {"Asia/Kolkata", "IND"}}
	winter := time.Date(2026, 1, 15, 12, 0, 0, 0, time.UTC)
	summer := time.Date(2026, 7, 15, 12, 0, 0, 0, time.UTC)
	if got := ZoneTimes(zones, winter); !reflect.DeepEqual(got, []ZoneTime{{"NYC", 7 * 60}, {"IND", 17*60 + 30}}) {
		t.Errorf("winter %v", got)
	}
	if got := ZoneTimes(zones, summer); got[0].Minutes != 8*60 {
		t.Errorf("summer %v", got)
	}
}

func TestZoneCellsComeLast(t *testing.T) {
	clock := Clock{Local: 9 * 60, UTC: 8 * 60, Zones: []ZoneTime{{"NYC", 4*60 + 5}}}
	cells := Cells(UTCTime.Bit(), nil, clock)
	labels := []string{}
	for _, c := range cells {
		labels = append(labels, c.Label)
	}
	if !reflect.DeepEqual(labels, []string{"LHM", "UTC", "NYC"}) {
		t.Fatalf("%v", labels)
	}
	if c := cells[2]; !c.HasValue || c.Value != "04:05" {
		t.Errorf("%+v", c)
	}
	// No ticked readings, only a zone: the widget still shows something.
	if got := Cells(0, readings(), Clock{Zones: clock.Zones}); len(got) != 1 || got[0].Label != "NYC" {
		t.Errorf("%+v", got)
	}
}
