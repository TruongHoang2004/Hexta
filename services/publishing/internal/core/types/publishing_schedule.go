package types

import (
	"errors"
	"slices"
	"time"
)

// Bulk scheduling limits.
const (
	BulkMaxItems      = 100
	BulkMaxPosts      = 500
	planMaxSlots      = 12
	planMaxGapMinutes = 7 * 24 * 60
	planHorizonDays   = 365
	// planLeadTime keeps a generated time from being already past when the posts are saved.
	planLeadTime = time.Minute
)

// Notes on a planned time.
const (
	PlanNoteSkipped = "conflicts_skipped"
	PlanNotePast    = "past_time"
)

// SchedulePlan spreads posts over local times of day. Times and weekdays are read in Timezone.
type SchedulePlan struct {
	// StartDate is YYYY-MM-DD; empty or past means today.
	StartDate, Timezone string
	TimeSlots           []string
	// Weekdays are 0 (Sunday) to 6; none means every day.
	Weekdays       []int
	MinGapMinutes  int
	AvoidConflicts bool
}

// PlannedTime is when one bulk item goes out. Skipped counts the slots passed over because of nearby posts.
type PlannedTime struct {
	At       time.Time
	Explicit bool
	Note     string
	Skipped  int
}

// Occupancy holds the times already taken on each channel.
type Occupancy map[string][]time.Time

// near reports whether any of the channels has a post within gap of at.
func (o Occupancy) near(channels []string, at time.Time, gap time.Duration) bool {
	for _, channel := range channels {
		for _, taken := range o[channel] {
			if d := taken.Sub(at); d < gap && d > -gap {
				return true
			}
		}
	}
	return false
}

func (o Occupancy) take(channels []string, at time.Time) {
	for _, channel := range channels {
		o[channel] = append(o[channel], at)
	}
}

// Gap is the minimum distance between posts of one channel; 30 minutes when unset.
func (p SchedulePlan) Gap() time.Duration {
	if p.MinGapMinutes == 0 {
		return 30 * time.Minute
	}
	return time.Duration(p.MinGapMinutes) * time.Minute
}

// Slots assigns count times after now. Times of day are built from calendar parts, so a clock change moves the instant
// and not the local time; two slots a clock change makes equal count once.
func (p SchedulePlan) Slots(count int, now time.Time, channels []string, taken Occupancy) ([]PlannedTime, error) {
	zone := p.Timezone
	if zone == "" {
		zone = "UTC"
	}
	loc, err := time.LoadLocation(zone)
	if err != nil || zone == "Local" {
		return nil, errors.New("unknown time zone")
	}
	if len(p.TimeSlots) == 0 || len(p.TimeSlots) > planMaxSlots {
		return nil, errors.New("give 1 to 12 times of day")
	}
	var clock [][2]int
	for _, slot := range p.TimeSlots {
		t, err := time.Parse("15:04", slot)
		if err != nil {
			return nil, errors.New("times of day are written HH:MM")
		}
		clock = append(clock, [2]int{t.Hour(), t.Minute()})
	}
	slices.SortFunc(clock, func(a, b [2]int) int { return (a[0]*60 + a[1]) - (b[0]*60 + b[1]) })
	for _, d := range p.Weekdays {
		if d < 0 || d > 6 {
			return nil, errors.New("weekdays are 0 (Sunday) to 6")
		}
	}
	if p.MinGapMinutes < 0 || p.MinGapMinutes > planMaxGapMinutes {
		return nil, errors.New("the minimum gap is at most one week")
	}
	today := now.In(loc)
	start := time.Date(today.Year(), today.Month(), today.Day(), 0, 0, 0, 0, loc)
	if p.StartDate != "" {
		d, err := time.ParseInLocation("2006-01-02", p.StartDate, loc)
		if err != nil {
			return nil, errors.New("the start date is written YYYY-MM-DD")
		}
		if d.After(start) {
			start = d
		}
	}
	result := make([]PlannedTime, 0, count)
	used := map[int64]bool{}
	skipped := 0
	for day := 0; day < planHorizonDays && len(result) < count; day++ {
		// Noon avoids a clock change at midnight moving the date.
		date := time.Date(start.Year(), start.Month(), start.Day()+day, 12, 0, 0, 0, loc)
		if len(p.Weekdays) > 0 && !slices.Contains(p.Weekdays, int(date.Weekday())) {
			continue
		}
		for _, slot := range clock {
			if len(result) == count {
				break
			}
			at := time.Date(date.Year(), date.Month(), date.Day(), slot[0], slot[1], 0, 0, loc).UTC()
			if at.Before(now.Add(planLeadTime)) || used[at.Unix()] || at.After(now.Add(PostMaxAhead)) {
				continue
			}
			if p.AvoidConflicts && taken.near(channels, at, p.Gap()) {
				skipped++
				continue
			}
			used[at.Unix()] = true
			planned := PlannedTime{At: at}
			if skipped > 0 {
				planned.Note, planned.Skipped, skipped = PlanNoteSkipped, skipped, 0
			}
			result = append(result, planned)
			if p.AvoidConflicts {
				taken.take(channels, at)
			}
		}
	}
	if len(result) < count {
		return nil, errors.New("the plan cannot place every post within a year; add times or weekdays")
	}
	return result, nil
}
