package ui

import "testing"

func TestMilliAndByteText(t *testing.T) {
	cases := []struct {
		milli int64
		bytes int64
		cpu   string
		mem   string
	}{
		{0, 0, "0", "0 B"},
		{250, 512, "250 mCPU", "512 B"},
		{1000, 2 * 1024 * 1024, "1 core", "2.0 Mi"},
		{1534, 3 * 1024 * 1024 * 1024, "1.53 cores", "3.0 Gi"},
		{8000, 1536, "8 cores", "1.5 Ki"},
	}
	for _, tc := range cases {
		if got := MilliText(tc.milli); got != tc.cpu {
			t.Errorf("MilliText(%d) = %q, want %q", tc.milli, got, tc.cpu)
		}
		if got := ByteText(tc.bytes); got != tc.mem {
			t.Errorf("ByteText(%d) = %q, want %q", tc.bytes, got, tc.mem)
		}
	}
}
