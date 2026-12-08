package types

import (
	"testing"
	"time"
)

func local(t *testing.T, zone, value string) time.Time {
	loc, err := time.LoadLocation(zone)
	if err != nil {
		t.Fatal(err)
	}
	at, err := time.ParseInLocation("2006-01-02 15:04", value, loc)
	if err != nil {
		t.Fatal(err)
	}
	return at.UTC()
}

func TestSchedulePlanSlots(t *testing.T) {
	zone := "Asia/Ho_Chi_Minh"
	now := local(t, zone, "2026-12-08 12:00")
	plan := SchedulePlan{Timezone: zone, TimeSlots: []string{"18:00", "09:00"}}
	got, err := plan.Slots(3, now, []string{"a"}, Occupancy{})
	if err != nil || !got[0].At.Equal(local(t, zone, "2026-12-08 18:00")) || !got[1].At.Equal(local(t, zone, "2026-12-09 09:00")) {
		t.Fatal(got, err)
	}
	// Weekdays only: 12 December 2026 is a Saturday.
	weekdays := SchedulePlan{StartDate: "2026-12-12", Timezone: zone, TimeSlots: []string{"09:00"}, Weekdays: []int{1}}
	if got, err = weekdays.Slots(2, now, nil, Occupancy{}); err != nil || !got[0].At.Equal(local(t, zone, "2026-12-14 09:00")) || !got[1].At.Equal(local(t, zone, "2026-12-21 09:00")) {
		t.Fatal(got, err)
	}
	// A nearby post pushes the slot on, but only on the chosen channels.
	avoid := SchedulePlan{Timezone: zone, TimeSlots: []string{"18:00"}, AvoidConflicts: true}
	taken := Occupancy{"a": {local(t, zone, "2026-12-08 18:10")}, "b": {local(t, zone, "2026-12-09 18:00")}}
	if got, err = avoid.Slots(1, now, []string{"a"}, taken); err != nil || got[0].Skipped != 1 || !got[0].At.Equal(local(t, zone, "2026-12-09 18:00")) {
		t.Fatal(got, err)
	}
	for _, bad := range []SchedulePlan{{Timezone: "Mars/Base", TimeSlots: []string{"09:00"}}, {TimeSlots: []string{"9am"}}, {}, {TimeSlots: []string{"09:00"}, Weekdays: []int{7}}} {
		if _, err := bad.Slots(1, now, nil, Occupancy{}); err == nil {
			t.Error("accepted", bad)
		}
	}
}

func TestSchedulePlanKeepsLocalTimeAcrossClockChanges(t *testing.T) {
	zone := "America/New_York"
	// Clocks jump from 02:00 to 03:00 on 14 March 2027.
	now := local(t, zone, "2027-03-12 12:00")
	plan := SchedulePlan{Timezone: zone, StartDate: "2027-03-13", TimeSlots: []string{"02:30", "03:30", "09:00"}}
	got, err := plan.Slots(8, now, nil, Occupancy{})
	if err != nil {
		t.Fatal(err)
	}
	loc, _ := time.LoadLocation(zone)
	seen := map[time.Time]bool{}
	for i, p := range got {
		if seen[p.At] || (i > 0 && p.At.Before(got[i-1].At)) {
			t.Fatal("repeated or unordered", got)
		}
		seen[p.At] = true
	}
	if at := got[len(got)-1].At.In(loc); at.Minute() != 30 && at.Hour() != 9 {
		t.Fatal(at)
	}
	if !seen[local(t, zone, "2027-03-13 09:00")] || !seen[local(t, zone, "2027-03-14 09:00")] {
		t.Fatal("09:00 stays 09:00 on both sides", got)
	}
}
