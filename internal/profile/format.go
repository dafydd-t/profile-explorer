package profile

import (
	"fmt"
	"strconv"
)

// Format renders a sample value in its unit.
func Format(v int64, unit string) string { return formatFloat(float64(v), unit) }

// FormatRate renders a value summed over step seconds as a per-second rate:
// CPU nanoseconds read as cores, bytes as bytes per second.
func FormatRate(v float64, stepSeconds float64, unit string) string {
	if stepSeconds <= 0 {
		return formatFloat(v, unit)
	}
	rate := v / stepSeconds
	switch unit {
	case "nanoseconds":
		return trimFloat(rate/1e9, 2) + " cores"
	case "bytes":
		return formatFloat(rate, unit) + "/s"
	default:
		return short(rate) + "/s"
	}
}

func formatFloat(v float64, unit string) string {
	switch unit {
	case "nanoseconds":
		return duration(v)
	case "bytes":
		return bytes(v)
	default:
		return short(v)
	}
}

func duration(ns float64) string {
	switch {
	case ns < 1e3:
		return trimFloat(ns, 0) + "ns"
	case ns < 1e6:
		return trimFloat(ns/1e3, 1) + "µs"
	case ns < 1e9:
		return trimFloat(ns/1e6, 1) + "ms"
	case ns < 60e9:
		return trimFloat(ns/1e9, 2) + "s"
	case ns < 3600e9:
		return trimFloat(ns/60e9, 1) + "min"
	case ns < 86400e9:
		return trimFloat(ns/3600e9, 1) + "h"
	default:
		return trimFloat(ns/86400e9, 1) + "d"
	}
}

func bytes(b float64) string {
	units := []string{"B", "KiB", "MiB", "GiB", "TiB", "PiB"}
	i := 0
	for b >= 1024 && i < len(units)-1 {
		b /= 1024
		i++
	}
	if i == 0 {
		return trimFloat(b, 0) + " B"
	}
	return trimFloat(b, 1) + " " + units[i]
}

func short(v float64) string {
	switch {
	case v >= 1e12:
		return trimFloat(v/1e12, 1) + "T"
	case v >= 1e9:
		return trimFloat(v/1e9, 1) + "G"
	case v >= 1e6:
		return trimFloat(v/1e6, 1) + "M"
	case v >= 1e4:
		return trimFloat(v/1e3, 1) + "k"
	default:
		return trimFloat(v, 0)
	}
}

func trimFloat(v float64, prec int) string {
	return strconv.FormatFloat(v, 'f', prec, 64)
}

// Percent returns part as a percentage of whole.
func Percent(part, whole int64) float64 {
	if whole == 0 {
		return 0
	}
	return float64(part) / float64(whole) * 100
}

// FormatPercent renders a percentage with precision that suits its size.
func FormatPercent(p float64) string {
	switch {
	case p == 0:
		return "0%"
	case p < 0.1:
		return "<0.1%"
	case p < 10:
		return fmt.Sprintf("%.1f%%", p)
	default:
		return fmt.Sprintf("%.0f%%", p)
	}
}
