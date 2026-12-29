package onyx

import (
	"strings"
	"testing"
)

func TestKmaxLimit(t *testing.T) {
	for raw, want := range map[string]int{
		"maximum-absolute ?\r\n 12 - 12111 KBs value\r\n": 12111,
		" <12-8991>":                 8991,
		"Maximum threshold: 3000 KB": 0,
		"12 - 85 %":                  0,
		"12 - 4 KB":                  0,
		"3 - 2096 KB":                0,
		"% Permission denied":        0,
	} {
		if got := parseKmaxLimit(strings.NewReader(raw)); got != want {
			t.Errorf("%q got %d want %d", raw, got, want)
		}
	}
}
