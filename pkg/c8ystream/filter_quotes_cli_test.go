package c8ystream_test

import (
	"net/url"
	"strings"
	"testing"
)

// The platform wants a quote inside a value of a query written twice. A script
// for version 2 can have it like that already.
func TestQuotesInFilters(t *testing.T) {
	for _, command := range []string{
		"devices|list|--name", "devices|list|--type", "devices|list|--owner",
		"agents|list|--name", "devicegroups|list|--name", "smartgroups|list|--name",
		"smartgroups|list|--deviceQuery", "deviceprofiles|list|--name",
		"inventory|find|--name", "inventory|find|--owner",
		"configuration|list|--name", "configuration|list|--description",
		"software|list|--name", "software|list|--softwareType", "software|list|--description",
		"firmware|list|--name", "firmware|list|--description",
		"software|versions|list|--software|1|--version", "software|versions|list|--software|1|--url",
		"firmware|versions|list|--firmware|1|--version",
		"firmware|patches|list|--firmware|1|--version", "firmware|patches|list|--firmware|1|--dependency",
		"devices|services|list|--device|1|--name", "devices|services|find|--serviceType",
	} {
		for value, want := range map[string]string{
			"it's":  "'it''s'",
			"it''s": "'it''s'",
			"it*":   "'it*'",
		} {
			t.Run(command+"/"+value, func(t *testing.T) {
				c := newCLI(t)
				_, code, message, _ := c.run(t, noPipe, append(strings.Split(command, "|"), value)...)
				if code != 0 {
					t.Fatalf("exit code %d: %s", code, message)
				}
				last, err := url.QueryUnescape(c.uris[len(c.uris)-1])
				if err != nil {
					t.Fatal(err)
				}
				if !strings.Contains(last, " eq "+want) {
					t.Errorf("sent %s, want the value %s", last, want)
				}
			})
		}
	}
}

// A name which refers to an object is taken as it is.
func TestQuotesInReferences(t *testing.T) {
	for args, want := range map[string]string{
		"devices|get|--id|it's":                     "'it''s'",
		"devices|services|get|--device|1|--id|it's": "'it''s'",
		"software|get|--id|it's":                    "'it''s'",
	} {
		t.Run(args, func(t *testing.T) {
			c := newCLI(t)
			c.run(t, noPipe, strings.Split(args, "|")...)
			sent, _ := url.QueryUnescape(strings.Join(c.uris, "\n"))
			if !strings.Contains(sent, " eq "+want) {
				t.Errorf("sent %s, want the value %s", sent, want)
			}
		})
	}
}
