package netmon

import (
	"fmt"
	"time"
)

// Rate formats a speed in bits per second: "0 kbps", "850 kbps", "12.4 Mbps", "1.20 Gbps".
func Rate(bps float64) (value, unit string) {
	switch {
	case bps >= 999.5e6:
		return fmt.Sprintf("%.2f", bps/1e9), "Gbps"
	case bps >= 99.95e6:
		return fmt.Sprintf("%.0f", bps/1e6), "Mbps"
	case bps >= 999.5e3:
		return fmt.Sprintf("%.1f", bps/1e6), "Mbps"
	}
	return fmt.Sprintf("%.0f", bps/1e3), "kbps"
}

// Bytes formats an amount of data using 1024-based units, as Windows does.
func Bytes(n uint64) string {
	f := float64(n)
	switch {
	case f >= 1<<30:
		return fmt.Sprintf("%.2f GB", f/(1<<30))
	case f >= 1<<20:
		return fmt.Sprintf("%.0f MB", f/(1<<20))
	}
	return fmt.Sprintf("%.0f KB", f/(1<<10))
}

// Millis formats a round trip time.
func Millis(d time.Duration) string {
	if d < time.Millisecond {
		return "<1 ms"
	}
	return fmt.Sprintf("%d ms", d.Milliseconds())
}

// Span formats how long an outage lasted: "45s", "3m 20s", "2h 05m".
func Span(d time.Duration) string {
	s := int(d.Round(time.Second).Seconds())
	switch {
	case s >= 3600:
		return fmt.Sprintf("%dh %02dm", s/3600, s%3600/60)
	case s >= 60:
		return fmt.Sprintf("%dm %02ds", s/60, s%60)
	}
	return fmt.Sprintf("%ds", s)
}
