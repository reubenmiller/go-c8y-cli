package c8ystream

import (
	"bytes"
	"testing"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output/shape"
)

func TestCSVStartsWithTheColumnsOfTheCommand(t *testing.T) {
	tests := []struct {
		name string
		docs []string
		want string
	}{
		{"the other properties follow, sorted by name",
			[]string{`{"b":1,"a":2,"time":"t","source":{"id":"5","self":"s"}}`},
			"time,source.id,list,a,b,source.self\nt,5,,2,1,s\n"},
		{"no other properties",
			[]string{`{"list":"x","time":"t","source":{"id":"5"}}`},
			"time,source.id,list\nt,5,x\n"},
		{"a column without a value stays",
			[]string{`{"time":"t","source":{"id":"5"},"z":1}`, `{"list":"x","time":"t","source":{"id":"5"},"z":2}`},
			"time,source.id,list,z\nt,5,,1\nt,5,x,2\n"},
		{"the values of a list are kept",
			[]string{`{"list":["x","y"],"time":"t","source":{"id":"5"}}`},
			"time,source.id,list.0,list.1\nt,5,x,y\n"},
		{"an empty list",
			[]string{`{"list":[],"time":"t","source":{"id":"5"}}`},
			"time,source.id,list\nt,5,[]\n"},
	}
	for _, test := range tests {
		t.Run(test.name, func(t *testing.T) {
			var out bytes.Buffer
			r := &selectionCSVRenderer{w: &out, cols: &columnSelector{}, all: shape.NewSelector("**"), separator: ",", header: true}
			startRowsWith(r, []string{"time", "source.id", "list"})
			for _, doc := range test.docs {
				if err := r.Write(jsondoc.New([]byte(doc))); err != nil {
					t.Fatal(err)
				}
			}
			if out.String() != test.want {
				t.Errorf("got:\n%swant:\n%s", out.String(), test.want)
			}
		})
	}
}
