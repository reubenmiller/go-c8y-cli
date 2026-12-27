package series

import (
	"errors"
	"slices"
	"testing"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
)

type warnings struct{ count int }

func (w *warnings) Warnf(string, ...interface{}) { w.count++ }

func TestRows(t *testing.T) {
	const series = `"series":[{"name":"T","type":"c8y_Temperature","unit":"C"},{"name":"H","type":"c8y_Humidity"}]`
	cases := []struct {
		name, body string
		want       []string
		warnings   int
	}{
		{"values", `{"values":{"2026-01-01T00:00:00.000Z":[{"min":1,"max":2.50},{"min":0,"max":0}],"2026-01-01T01:00:00.000Z":[null,{"min":3,"max":3}]},` + series + `,"truncated":false}`, []string{
			`{"time":"2026-01-01T00:00:00.000Z","source":{"id":"11"},"series":"c8y_Temperature.T","unit":"C","min":1,"max":2.50}`,
			`{"time":"2026-01-01T00:00:00.000Z","source":{"id":"11"},"series":"c8y_Humidity.H","unit":"","min":0,"max":0}`,
			`{"time":"2026-01-01T01:00:00.000Z","source":{"id":"11"},"series":"c8y_Humidity.H","unit":"","min":3,"max":3}`,
		}, 0},
		{"functions", `{"values":{"a":[{"stdDevSamp":7,"stdDevPop":6,"count":5,"sum":4,"avg":3}]},` + series + `,"truncated":true}`, []string{
			`{"time":"a","source":{"id":"11"},"series":"c8y_Temperature.T","unit":"C","avg":3,"sum":4,"count":5,"stdDevPop":6,"stdDevSamp":7}`,
		}, 1},
		{"no values", `{"values":{},"series":[],"truncated":false}`, nil, 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			log := &warnings{}
			seq, ok := rows(op.OK(jsonmodels.NewMeasurementSeriesWithDevice([]byte(tc.body), "11", "")), log).(func(func(jsondoc.JSONDoc, error) bool))
			if !ok {
				t.Fatal("not a sequence of documents")
			}
			var got []string
			for doc, err := range seq {
				if err != nil {
					t.Fatal(err)
				}
				got = append(got, string(doc.Bytes()))
			}
			if !slices.Equal(got, tc.want) {
				t.Errorf("got %q\nwant %q", got, tc.want)
			}
			for range seq {
				break // the consumer can stop at any time
			}
			if log.count != tc.warnings {
				t.Errorf("%d warnings, want %d", log.count, tc.warnings)
			}
		})
	}
}

func TestRowsKeepsAnError(t *testing.T) {
	failed := op.Failed[jsonmodels.MeasurementSeries](errors.New("failed"), false)
	if got, ok := rows(failed, &warnings{}).(op.Result[jsonmodels.MeasurementSeries]); !ok || got.Err == nil {
		t.Errorf("got %#v", got)
	}
}
