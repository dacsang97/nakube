package ui

import (
	"fmt"
	"math"
	"strconv"
)

// MilliText formats millicores as decimal cores: 250 becomes "0.25".
func MilliText(milli int64) string {
	return CPUText(float64(milli) / 1000)
}

// CPUText formats decimal cores without a suffix or trailing zeros.
func CPUText(cores float64) string {
	if cores <= 0 {
		return "0"
	}
	// Keep nanocore precision without displaying floating-point noise.
	return strconv.FormatFloat(math.Round(cores*1e9)/1e9, 'f', -1, 64)
}

// ByteText formats a byte count in binary units with one decimal.
func ByteText(n int64) string {
	const (
		ki = 1024
		mi = 1024 * ki
		gi = 1024 * mi
	)
	switch {
	case n >= gi:
		return fmt.Sprintf("%.1f Gi", float64(n)/float64(gi))
	case n >= mi:
		return fmt.Sprintf("%.1f Mi", float64(n)/float64(mi))
	case n >= ki:
		return fmt.Sprintf("%.1f Ki", float64(n)/float64(ki))
	default:
		return fmt.Sprintf("%d B", n)
	}
}
