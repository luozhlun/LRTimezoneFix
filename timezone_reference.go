package main

import (
	"fmt"
	"math"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/ringsaturn/tzf"
	_ "time/tzdata"
)

const timezoneTransitionWarningWindow = 24 * time.Hour

// GPSTimezoneReference supplies the preferred repair offset when GPS is usable.
type GPSTimezoneReference struct {
	Status            string  `json:"status"`
	Latitude          float64 `json:"latitude"`
	Longitude         float64 `json:"longitude"`
	Coordinates       string  `json:"coordinates"`
	Timezone          string  `json:"timezone"`
	ReferenceTime     string  `json:"referenceTime"`
	DateSource        string  `json:"dateSource"`
	Offset            string  `json:"offset"`
	DSTLabel          string  `json:"dstLabel"`
	NeedsManualReview bool    `json:"needsManualReview"`
	Warning           string  `json:"warning"`
	Note              string  `json:"note"`
}

var (
	timezoneFinderOnce sync.Once
	timezoneFinder     tzf.F
	timezoneFinderErr  error
	// tzf returns names from its finite timezone dataset; locations are immutable
	// after loading, so successful rules can be shared across photos.
	timezoneLocations sync.Map
)

func analyzePhotoMetadata(file string, m metadata) analysisResult {
	result := analyzeMetadata(file, m)
	ref := buildGPSTimezoneReference(m, result)
	if ref.Status == "available" {
		if ref.NeedsManualReview {
			result = analysisResult{File: file, Meta: m, State: stateAmbiguous, Reason: ref.Warning}
		} else {
			result = analyzeMetadataWithTargetOffset(file, m, ref.Offset)
		}
	}
	result.GPSReference = ref
	return result
}

func buildGPSTimezoneReference(m metadata, result analysisResult) GPSTimezoneReference {
	ref := GPSTimezoneReference{Status: "missing_gps", Note: "照片未提供可用的 GPS 坐标。"}
	if strings.TrimSpace(m.GPSLatitude) == "" || strings.TrimSpace(m.GPSLongitude) == "" {
		return ref
	}

	latitude, latErr := strconv.ParseFloat(strings.TrimSpace(m.GPSLatitude), 64)
	longitude, lngErr := strconv.ParseFloat(strings.TrimSpace(m.GPSLongitude), 64)
	if latErr != nil || lngErr != nil || math.IsNaN(latitude) || math.IsNaN(longitude) || math.IsInf(latitude, 0) || math.IsInf(longitude, 0) || latitude < -90 || latitude > 90 || longitude < -180 || longitude > 180 {
		ref.Status = "invalid_gps"
		ref.Note = "照片中的 GPS 坐标格式无效，无法推算地理时区。"
		return ref
	}
	ref.Latitude = latitude
	ref.Longitude = longitude
	ref.Coordinates = fmt.Sprintf("%.6f, %.6f", latitude, longitude)

	finder, err := getTimezoneFinder()
	if err != nil {
		ref.Status = "lookup_failed"
		ref.Note = "离线时区边界数据加载失败，无法提供 GPS 时区参考。"
		return ref
	}
	timezoneName := finder.GetTimezoneName(longitude, latitude)
	if timezoneName == "" {
		ref.Status = "timezone_not_found"
		ref.Note = "未能从该 GPS 坐标确定地理时区。"
		return ref
	}
	location, err := loadTimezoneLocation(timezoneName)
	if err != nil {
		ref.Status = "lookup_failed"
		ref.Note = "已找到地理时区，但无法加载其历史规则。"
		return ref
	}
	ref.Timezone = timezoneName

	wallUTC, ambiguity, wallErr := captureInstant(firstNonEmpty(result.TargetLocal, m.SubSecDateTimeOriginal, m.DateTimeOriginal), location)
	gpsUTC, hasGPSClock := parseGPSDateTime(m.GPSDateTime)
	centerUTC := wallUTC
	ref.DateSource = "拍摄当地时间"
	if hasGPSClock {
		centerUTC = gpsUTC
		ref.DateSource = "GPS UTC 时间"
	} else if wallErr != nil {
		ref.Status = "missing_date"
		ref.Note = "已找到地理时区，但照片缺少可用于判断当日偏移的拍摄日期。"
		return ref
	}

	localTime := centerUTC.In(location)
	ref.Status = "available"
	ref.ReferenceTime = localTime.Format("2006:01:02 15:04:05")
	_, offsetSeconds := localTime.Zone()
	ref.Offset = formatOffset(offsetSeconds / 60)
	if localTime.IsDST() {
		zone, _ := localTime.Zone()
		ref.DSTLabel = "是"
		if zone != "" {
			ref.DSTLabel += "（" + zone + "）"
		}
	} else {
		zone, _ := localTime.Zone()
		ref.DSTLabel = "否"
		if zone != "" && !strings.HasPrefix(zone, "+") && !strings.HasPrefix(zone, "-") {
			ref.DSTLabel += "（" + zone + "）"
		}
	}
	if ambiguity == "ambiguous" {
		ref.Offset = "存在两种可能"
		ref.DSTLabel = "无法唯一判断"
	} else if ambiguity == "nonexistent" {
		ref.Offset = "当地时间不存在"
		ref.DSTLabel = "无法判断"
	}

	warnings := make([]string, 0, 2)
	if ambiguity == "ambiguous" {
		warnings = append(warnings, "该当地时间位于时钟回拨产生的重复时段，可能对应两个 UTC 时刻。")
	} else if ambiguity == "nonexistent" {
		warnings = append(warnings, "该当地时间位于时钟拨快跳过的时段，在此时区中不存在。")
	}
	if offsetSeconds%60 != 0 || abs(offsetSeconds/60) > maxOffsetMinutes {
		warnings = append(warnings, "该历史时区偏移无法用照片的时区字段准确表示。")
	}
	// A GPS timestamp can be stale. It must not mask a gap, repeated hour
	// or different seasonal rule at the actual capture wall clock.
	transition, near := nearestOffsetTransition(centerUTC, location, timezoneTransitionWarningWindow)
	if hasGPSClock && wallErr == nil && ambiguity == "" {
		_, wallOffset := wallUTC.In(location).Zone()
		if wallOffset != offsetSeconds {
			warnings = append(warnings, "GPS 时间与拍摄当地时间对应的时区偏移不同，请核对拍摄日期。")
		}
		if !near {
			transition, near = nearestOffsetTransition(wallUTC, location, timezoneTransitionWarningWindow)
		}
	}
	if near {
		warnings = append(warnings, fmt.Sprintf("拍摄前后 24 小时内有时区切换，%s 从 %s 调整为 %s。", transition.Local.Format("2006-01-02 15:04"), formatOffset(transition.Before/60), formatOffset(transition.After/60)))
	}
	if len(warnings) > 0 {
		ref.NeedsManualReview = true
		ref.Warning = strings.Join(warnings, " ")
	}
	ref.Note = "默认优先采用 GPS 地理时区；保留拍摄钟面时间。偏移切换前后 24 小时或当地时间不唯一时，需人工检查。"
	return ref
}

func getTimezoneFinder() (tzf.F, error) {
	timezoneFinderOnce.Do(func() {
		timezoneFinder, timezoneFinderErr = tzf.NewDefaultFinder()
	})
	return timezoneFinder, timezoneFinderErr
}

func loadTimezoneLocation(name string) (*time.Location, error) {
	if cached, ok := timezoneLocations.Load(name); ok {
		return cached.(*time.Location), nil
	}
	location, err := time.LoadLocation(name)
	if err != nil {
		return nil, err
	}
	actual, _ := timezoneLocations.LoadOrStore(name, location)
	return actual.(*time.Location), nil
}

func captureInstant(value string, location *time.Location) (time.Time, string, error) {
	parsed, err := parseExifDate(value)
	if err != nil {
		return time.Time{}, "", err
	}
	wall := parsed.Time
	instants := possibleUTCInstants(wall, location)
	switch len(instants) {
	case 0:
		// A normalized time inside a gap is only used to find the transition.
		local := time.Date(wall.Year(), wall.Month(), wall.Day(), wall.Hour(), wall.Minute(), wall.Second(), wall.Nanosecond(), location)
		return local.UTC(), "nonexistent", nil
	case 1:
		return instants[0], "", nil
	default:
		return instants[0], "ambiguous", nil
	}
}

func parseGPSDateTime(value string) (time.Time, bool) {
	parsed, err := parseExifDate(value)
	if err != nil || parsed.RawOffset == "" {
		return time.Time{}, false
	}
	offsetMinutes, err := parseOffset(parsed.RawOffset)
	if err != nil {
		return time.Time{}, false
	}
	return parsed.Time.Add(-time.Duration(offsetMinutes) * time.Minute), true
}

func possibleUTCInstants(wall time.Time, location *time.Location) []time.Time {
	start := wall.Add(-24 * time.Hour)
	_, initial := start.In(location).Zone()
	offsets := map[int]bool{initial: true}
	for _, change := range offsetTransitions(start, wall.Add(24*time.Hour), location) {
		offsets[change.After] = true
	}
	instants := make([]time.Time, 0, len(offsets))
	for offset := range offsets {
		candidate := wall.Add(-time.Duration(offset) * time.Second)
		local := candidate.In(location)
		if sameWallClock(wall, local) {
			instants = append(instants, candidate)
		}
	}
	sort.Slice(instants, func(i, j int) bool { return instants[i].Before(instants[j]) })
	return instants
}

func sameWallClock(a, b time.Time) bool {
	return a.Year() == b.Year() && a.Month() == b.Month() && a.Day() == b.Day() &&
		a.Hour() == b.Hour() && a.Minute() == b.Minute() && a.Second() == b.Second() && a.Nanosecond() == b.Nanosecond()
}

type offsetTransition struct {
	UTC    time.Time
	Local  time.Time
	Before int
	After  int
}

// Walk the actual IANA rule boundaries instead of probing the interval every
// 30 minutes. A zone boundary may change just the name, without moving clocks.
func offsetTransitions(start, end time.Time, location *time.Location) []offsetTransition {
	var changes []offsetTransition
	for cursor := start.Add(-time.Second).In(location); cursor.Before(end); {
		_, next := cursor.ZoneBounds()
		if next.IsZero() || next.After(end) {
			break
		}
		if !next.After(cursor) {
			// A projected POSIX rule can end at day 365 of a leap year.
			next = time.Date(cursor.UTC().Year()+1, 1, 1, 0, 0, 0, 0, time.UTC).In(location)
			if next.After(end) {
				break
			}
		}
		_, before := cursor.Zone()
		_, after := next.Zone()
		if before != after && !next.Before(start) {
			changes = append(changes, offsetTransition{UTC: next.UTC(), Local: next, Before: before, After: after})
		}
		cursor = next
	}
	return changes
}

func nearestOffsetTransition(center time.Time, location *time.Location, window time.Duration) (offsetTransition, bool) {
	var best offsetTransition
	for _, change := range offsetTransitions(center.Add(-window), center.Add(window), location) {
		if best.UTC.IsZero() || change.UTC.Sub(center).Abs() < best.UTC.Sub(center).Abs() {
			best = change
		}
	}
	return best, !best.UTC.IsZero()
}
