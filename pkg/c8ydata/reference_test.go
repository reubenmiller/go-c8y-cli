package c8ydata

import "testing"

func TestSplitReference(t *testing.T) {
	tests := []struct {
		value, scheme, rest string
	}{
		{"id:12", "id", "12"},
		{"id#12", "id", "12"},
		{"name:ext:my device", "name", "ext:my device"},
		{"name|ext:my|device", "name", "ext:my|device"},
		{"name~a:b", "name", "a:b"},
		{" query^name eq 'a:b' ", "query", "name eq 'a:b'"},
		{"ext:c8y_Serial:00:1A|2B", "ext", "c8y_Serial:00:1A|2B"},
		{"ext|c8y_Serial|00:1A|2B", "ext", "c8y_Serial:00:1A|2B"},
		{"ext#my:type#a:b", "ext", "my%3Atype:a:b"},
		{"ext!my%type!a", "ext", "my%25type:a"},
		{"ext;t;", "ext", "t:"},
		{"ext|my:type", "ext", "my%3Atype"}, // no external id
		{"ext:only", "ext", "only"},
		{"name:", "name", ""},
		{"name|", "name", ""},
		// names
		{"ext-gateway-01", "", ""},
		{"ext_a_b", "", ""},
		{"ext/a/b", "", ""},
		{"name.tag", "", ""},
		{"name 1", "", ""},
		{"name*", "", ""},
		{"query?", "", ""},
		{"id,name", "", ""},
		{"id=5", "", ""},
		{"extra:a", "", ""},
		{"Ext:a:b", "", ""},
		{"my|name", "", ""},
		{":a", "", ""},
		{"ext", "", ""},
		{"", "", ""},
	}
	for _, test := range tests {
		scheme, rest, ok := SplitReference(test.value)
		if scheme != test.scheme || rest != test.rest || ok != (test.scheme != "") {
			t.Errorf("%q: got %q %q %v, want %q %q", test.value, scheme, rest, ok, test.scheme, test.rest)
		}
	}
}
