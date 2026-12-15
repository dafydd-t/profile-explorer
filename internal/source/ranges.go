package source

import (
	"fmt"
	"strconv"
	"strings"
	"time"
)

// Ranges are the time ranges the explorer cycles through.
var Ranges = []string{"5m", "15m", "1h", "3h", "6h", "12h", "24h", "2d", "7d"}

// ParseRange parses a range such as "15m" or "7d".
func ParseRange(s string) (time.Duration, error) {
	if days, ok := strings.CutSuffix(s, "d"); ok {
		n, err := strconv.Atoi(days)
		if err != nil || n <= 0 {
			return 0, fmt.Errorf("invalid range %q", s)
		}
		return time.Duration(n) * 24 * time.Hour, nil
	}
	d, err := time.ParseDuration(s)
	if err != nil || d <= 0 {
		return 0, fmt.Errorf("invalid range %q: use a duration such as 15m, 6h or 7d", s)
	}
	return d, nil
}
