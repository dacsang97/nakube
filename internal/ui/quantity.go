package ui

import (
	"fmt"
	"math"
	"strconv"
)

// MilliText formats CPU millicores: whole cores without a unit, else "250m".
func MilliText(milli int64) string {
	if milli%1000 == 0 {
		return strconv.FormatInt(milli/1000, 10)
	}
	return strconv.FormatInt(milli, 10) + "m"
}

// CPUText formats a CPU amount given in cores for a chart, with its unit
// spelled out: "250 mCPU" under one core, else "1.5 cores". Kubernetes's
// bare "250m" reads as minutes beside a "5m / 15m / 1h" range.
func CPUText(cores float64) string {
	switch {
	case cores <= 0:
		return "0"
	case cores < 1:
		m := cores * 1000
		if m < 10 {
			return strconv.FormatFloat(math.Round(m*10)/10, 'f', -1, 64) + " mCPU"
		}
		return strconv.Itoa(int(math.Round(m))) + " mCPU"
	case cores == 1:
		return "1 core"
	default:
		return strconv.FormatFloat(math.Round(cores*100)/100, 'f', -1, 64) + " cores"
	}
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
