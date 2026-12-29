package c8ystream_test

import (
	"regexp"
	"strconv"
	"strings"
	"testing"
)

// A float flag is not widened from float32. The number is compared, as jsonnet
// writes 0.1 as 0.10000000000000001, which is the same float64.
func TestFloatFlagPrecision(t *testing.T) {
	ramp := regexp.MustCompile(`"creationRamp": *([^,}\s]+)`)
	for _, value := range []string{"0.02", "0.1", "15"} {
		want, _ := strconv.ParseFloat(value, 64)
		for _, args := range []string{
			"bulkoperations|create|--group|11|--startDate|2026-01-01T00:00:00Z|--operation|a=1",
			"bulkoperations|update|--id|11",
		} {
			c := newCLI(t)
			out, code, message, _ := c.run(t, noPipe, append(strings.Split(args, "|"), "--creationRampSec", value, "--dry", "--dryFormat", "json")...)
			match := ramp.FindStringSubmatch(out)
			if code != 0 || match == nil {
				t.Fatalf("%s %s: exit code %d: %s\n%s", args, value, code, message, out)
			}
			if got, err := strconv.ParseFloat(match[1], 64); err != nil || got != want {
				t.Errorf("%s %s: sent %s", args, value, match[1])
			}
		}
	}
}
