package series

import (
	"encoding/json"

	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/tidwall/gjson"
)

type warner interface {
	Warnf(format string, args ...interface{})
}

type source struct {
	ID string `json:"id"`
}

// row is one value of the output. The platform only sends the functions which
// were asked for, so the others are left out.
type row struct {
	Time   string `json:"time"`
	Source source `json:"source"`
	Series string `json:"series"`
	Unit   string `json:"unit"`

	Min        json.RawMessage `json:"min,omitempty"`
	Max        json.RawMessage `json:"max,omitempty"`
	Avg        json.RawMessage `json:"avg,omitempty"`
	Sum        json.RawMessage `json:"sum,omitempty"`
	Count      json.RawMessage `json:"count,omitempty"`
	StdDevPop  json.RawMessage `json:"stdDevPop,omitempty"`
	StdDevSamp json.RawMessage `json:"stdDevSamp,omitempty"`
}

// rows returns one document per time and series. The response has one object
// with all values, keyed by the time, which can neither be shown as a table nor
// be used by another command. An error and a dry run are returned as they are.
func rows(result op.Result[jsonmodels.MeasurementSeries], log warner) any {
	values := result.Data.Get("values")
	if result.Err != nil || !values.IsObject() {
		return result
	}
	if result.Data.IsTruncated() {
		log.Warnf("The platform did not return all values of device %s. Use a shorter time range or a larger aggregation interval", result.Data.DeviceID)
	}
	series := result.Data.GetSeries()
	return func(yield func(jsondoc.JSONDoc, error) bool) {
		// in the order of the response, which is sorted by time
		values.ForEach(func(time, items gjson.Result) bool {
			for i, item := range items.Array() {
				if !item.IsObject() || i >= len(series) {
					continue // the series has no value at this time
				}
				r := row{Time: time.String(), Source: source{ID: result.Data.DeviceID}, Series: series[i].GetSeries(), Unit: series[i].Unit}
				err := json.Unmarshal([]byte(item.Raw), &r)
				if err != nil {
					return yield(jsondoc.Empty(), err)
				}
				doc, err := json.Marshal(r)
				if !yield(jsondoc.New(doc), err) {
					return false
				}
			}
			return true
		})
	}
}
