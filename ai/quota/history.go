package quota

import (
	"fmt"
	"time"
)

// HistorySample is one stored history snapshot: the store's row ID and the
// snapshot it holds.
type HistorySample struct {
	ID    uint
	Usage *ProviderUsage
}

type dailyExtreme struct {
	minID, maxID uint
	min, max     float64
}

// DailyExtremeIDs returns the IDs of the samples worth keeping for each
// provider and local day (in location): the lowest and highest observation of
// each quota window, as the chart displays it, and for days with no numeric
// window the day's last sample. Stores use it both to compact completed days
// and to answer Daily history queries, so the two always agree.
func DailyExtremeIDs(samples []HistorySample, location *time.Location) map[uint]bool {
	extremes := make(map[string]dailyExtreme)
	lastByDay := make(map[string]uint)
	numericDay := make(map[string]bool)
	for _, sample := range samples {
		usage := sample.Usage
		day := usage.ProviderUUID + ":" + usage.FetchedAt.In(location).Format("2006-01-02")
		lastByDay[day] = sample.ID
		for _, window := range usage.Windows {
			if window == nil {
				continue
			}
			var value float64
			mode := "percent"
			switch {
			case window.Countable():
				value = max(0, min(100, 100-window.UsedPercent))
				if window.Available != nil {
					// The chart prefers reported available over derived usage.
					// Select daily extrema from that same displayed value.
					value = max(0, min(100, *window.Available/window.Limit*100))
				}
			case window.Available != nil:
				value = *window.Available
				mode = "available"
			default:
				continue
			}
			numericDay[day] = true
			key := fmt.Sprintf("%s:%s:%d:%s:%s:%s", day, window.Key, window.WindowMinutes, window.Unit, window.CurrencyCode, mode)
			extreme, exists := extremes[key]
			if !exists {
				extremes[key] = dailyExtreme{minID: sample.ID, maxID: sample.ID, min: value, max: value}
				continue
			}
			if value < extreme.min {
				extreme.min, extreme.minID = value, sample.ID
			}
			if value > extreme.max {
				extreme.max, extreme.maxID = value, sample.ID
			}
			extremes[key] = extreme
		}
	}
	keep := make(map[uint]bool)
	for _, extreme := range extremes {
		keep[extreme.minID] = true
		keep[extreme.maxID] = true
	}
	for day, id := range lastByDay {
		if !numericDay[day] {
			keep[id] = true
		}
	}
	return keep
}
