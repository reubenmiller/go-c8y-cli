package flags

import (
	"crypto/x509"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"slices"
	"strconv"
	"strings"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8yquery"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/fileguard"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/stream"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/timestamp"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/url"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/c8ydata"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/iterator"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/jsonUtilities"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/mapbuilder"
	"github.com/spf13/cobra"
	"github.com/tidwall/gjson"
)

type Action interface {
	Run(interface{}) (interface{}, error)
}

// GetOption gets the value from a flag and returns the value which can be set accordingly
type GetOption func(cmd *cobra.Command, inputIterators *RequestInputIterators) (name string, value interface{}, err error)

// WithQueryParameters returns a query parameter values given from command line arguments
func WithQueryParameters(cmd *cobra.Command, query *QueryTemplate, inputIterators *RequestInputIterators, opts ...GetOption) (err error) {
	totalIterators := 0
	for _, opt := range opts {
		name, value, err := opt(cmd, inputIterators)
		if err != nil {
			return err
		}
		if name == "" {
			continue
		}
		if value == nil {
			continue
		}
		switch v := value.(type) {
		case iterator.Iterator:
			query.SetVariable(name, v)
			if v.IsBound() {
				totalIterators++
			}
		case map[string]string:
			for key, val := range v {
				if val != "" {
					query.SetVariable(key, url.EscapeQueryStringStrict(val))
				}
			}
		case map[string][]string:
			// Collect values
			for key, values := range v {
				encodedValues := make([]string, 0, len(values))
				for _, value := range values {
					encodedValues = append(encodedValues, url.EscapeQueryStringStrict(value))
				}
				query.SetVariable(key, encodedValues)
			}
		case AnyString:
			query.SetVariable(name, string(v))
		default:
			strValue := fmt.Sprintf("%v", v)
			if strValue != "" {
				// keep value as interface, but filter out empty string values
				query.SetVariable(name, v)
			}
		}
	}
	if totalIterators > 0 {
		inputIterators.Total += totalIterators
		inputIterators.Query = query
	}
	return
}

// WithPathParameters returns a path parameter values given from command line arguments
func WithPathParameters(cmd *cobra.Command, path *StringTemplate, inputIterators *RequestInputIterators, opts ...GetOption) (err error) {
	totalIterators := 0
	for _, opt := range opts {
		name, value, err := opt(cmd, inputIterators)
		if err != nil {
			return err
		}
		if name != "" {
			switch v := value.(type) {
			case []string:
				if len(v) > 0 {
					path.SetVariable(name, url.PathEscape(strings.Join(v, ",")))
				}

			case []int:
				if len(v) > 0 {
					path.SetVariable(name, strings.Trim(strings.Join(strings.Fields(fmt.Sprint(v)), ","), "[]"))
				}

			case iterator.Iterator:
				v1 := iterator.NewStringIterator(v, func(s string) string {
					return url.PathEscape(s)
				})
				path.SetVariable(name, v1)
				if v1.IsBound() {
					totalIterators++
				}

			default:
				strValue := fmt.Sprintf("%v", value)
				if strValue != "" {
					path.SetVariable(name, url.PathEscape(strValue))
				}
			}
		}
	}

	if err := path.CheckRequired(); err != nil {
		return err
	}

	if totalIterators > 0 {
		inputIterators.Total += totalIterators
		inputIterators.Path = path
	}
	return
}

// WithParameters returns a string from command line arguments
func WithParameters(cmd *cobra.Command, path *StringTemplate, inputIterators *RequestInputIterators, opts ...GetOption) (err error) {
	totalIterators := 0
	for _, opt := range opts {
		name, value, err := opt(cmd, inputIterators)
		if err != nil {
			return err
		}
		if name != "" {
			switch v := value.(type) {
			case []string:
				if len(v) > 0 {
					path.SetVariable(name, strings.Join(v, ","))
				}

			case []int:
				if len(v) > 0 {
					path.SetVariable(name, strings.Trim(strings.Join(strings.Fields(fmt.Sprint(v)), ","), "[]"))
				}

			case iterator.Iterator:
				path.SetVariable(name, v)
				if v.IsBound() {
					totalIterators++
				}

			default:
				strValue := fmt.Sprintf("%v", value)
				if strValue != "" {
					path.SetVariable(name, strValue)
				}
			}
		}
	}

	if err := path.CheckRequired(); err != nil {
		return err
	}

	if totalIterators > 0 {
		inputIterators.Total += totalIterators
		inputIterators.Path = path
	}
	return
}

// WithHeaders sets header values from command line arguments
func WithHeaders(cmd *cobra.Command, header http.Header, inputIterators *RequestInputIterators, opts ...GetOption) (err error) {
	for _, opt := range opts {
		name, value, err := opt(cmd, inputIterators)
		if err != nil {
			return err
		}
		if name != "" {
			switch v := value.(type) {
			case map[string]string:
				for key, val := range v {
					header.Add(key, val)
				}
			case map[string][]string:
				for key, values := range v {
					for _, val := range values {
						header.Add(key, val)
					}
				}
			default:
				headerValue := fmt.Sprintf("%v", value)
				header.Add(name, headerValue)
			}
		}
	}
	return
}

// WithBody returns a body from given command line arguments
func WithBody(cmd *cobra.Command, body *mapbuilder.MapBuilder, inputIterators *RequestInputIterators, opts ...GetOption) (err error) {
	totalIterators := 0
	iteratorSources := []string{}
	for _, opt := range opts {
		name, value, err := opt(cmd, inputIterators)
		if err != nil {
			return err
		}

		switch v := value.(type) {
		case iterator.Iterator:
			err = body.Set(name, value)
			if v.IsBound() {
				iteratorSources = append(iteratorSources, name)
				totalIterators++
			}
		case RawString:
			if v != "" {
				body.SetRaw(string(v))
			}
		case string:
			// only set non-empty values by default
			if v != "" {
				err = body.Set(name, v)
			}

		case AnyString:
			// Allow any string even empty values
			err = body.Set(name, v)

		case Template:
			body.AppendTemplate(string(v))
			if body.TemplateIterator == nil {
				body.TemplateIterator = iterator.NewRangeIterator(1, 100000000, 1)
			}

		case TemplateVariables:
			body.SetTemplateVariables(v)

		case DefaultTemplateString:
			// the body will build on this template (it can override it)
			body.PrependTemplate(string(v))

		case RequiredTemplateString:
			// the template will override values in the body
			body.AppendTemplate(string(v))

		case RequiredKeys:
			body.SetRequiredKeys(v...)

		case FilePath:
			if v != "" {
				body.SetFile(string(v))
			}

		case map[string]interface{}:
			if v != nil {
				if name != "" {
					err = body.Set(name, v)
				} else {
					body.SetOptionalMap(v)
				}
			}
		default:
			if name != "" {
				err = body.Set(name, value)
			}
		}
		if err != nil {
			return err
		}
	}
	if totalIterators > 0 {
		inputIterators.Total += totalIterators
		inputIterators.Body = body

		if len(iteratorSources) > 0 {
			// TODO: Assign values to input template
			body.TemplateIteratorNames = iteratorSources
		}
	}
	return nil
}

// WithBoolValue adds a boolean value from cli arguments to a query parameter
func WithBoolValue(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		src, dst, format := UnpackGetterOptions("", opts...)
		if cmd.Flags().Changed(src) {
			value, err := cmd.Flags().GetBool(src)

			if format != "" {
				if !value {
					return "", false, nil
				}
				formattedValue := applyFormatter(format, value)

				if jsonUtilities.IsJSONObject([]byte(formattedValue)) {
					jsonValue := make(map[string]interface{})
					if err := jsonUtilities.ParseJSON(formattedValue, jsonValue); err == nil {
						return dst, jsonValue, err
					}
				}
				return dst, formattedValue, err
			}
			return dst, value, err
		}
		return "", false, nil
	}
}

// WithBooleanAsString adds a boolean value from cli arguments where the flag accepts a value
func WithBooleanAsString(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		src, dst, format := UnpackGetterOptions("", opts...)
		if cmd.Flags().Changed(src) {
			value, err := cmd.Flags().GetString(src)

			if err != nil {
				return "", false, err
			}

			if format != "" {
				boolValue, err := strconv.ParseBool(applyFormatter(format, value))
				return dst, boolValue, err
			}
			boolValue, err := strconv.ParseBool(value)
			return dst, boolValue, err
		}
		return "", false, nil
	}
}

// WithDefaultBoolValue sets a boolean value regardless if the value has been provided by the flag or not
func WithDefaultBoolValue(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		src, dst, format := UnpackGetterOptions("", opts...)
		value, err := cmd.Flags().GetBool(src)

		if format != "" {
			if !value {
				return "", false, nil
			}
			formattedValue := applyFormatter(format, value)

			if jsonUtilities.IsJSONObject([]byte(formattedValue)) {
				jsonValue := make(map[string]interface{})
				if err := jsonUtilities.ParseJSON(formattedValue, jsonValue); err == nil {
					return dst, jsonValue, err
				}
			}
			return dst, formattedValue, err
		}
		return dst, value, err
	}
}

// WithOptionalFragment adds fragment if the boolean value is true a boolean value from cli arguments to a query parameter
func WithOptionalFragment(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		src, dst, format := UnpackGetterOptions("", opts...)
		value, err := cmd.Flags().GetBool(src)
		if err != nil {
			return "", "", err
		}
		if value {
			if format == "" {
				return dst, struct{}{}, err
			}

			return dst, format, err
		}
		return "", "", err
	}
}

// WithStringValue adds a string value from cli arguments
func WithStringValue(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {

		src, dst, format := UnpackGetterOptions("%s", opts...)

		if inputIterators != nil && inputIterators.PipeOptions != nil {
			if inputIterators.PipeOptions.Name == src {
				inputIterators.PipeOptions.Format = format
				return WithPipelineIterator(inputIterators.PipeOptions)(cmd, inputIterators)
			}
		}

		if cmd.Flag(src) == nil {
			return "", nil, nil
		}

		value, err := cmd.Flags().GetString(src)
		if err != nil {
			return dst, value, err
		}
		// `-`/`-.path` resolves from the shared input item per iteration so
		// multiple flags can read the same piped object.
		if iter, ok := inputIterators.InputRef(cmd, src, value, format); ok {
			return dst, iter, nil
		}
		if value == "" {
			// don't assign the value anywhere
			dst = ""
		}
		return dst, applyFormatter(format, value), err
	}
}

// WithAnyStringValue adds a string from cli arguments but allows the user to set an empty string
func WithAnyStringValue(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {

		src, dst, format := UnpackGetterOptions("%s", opts...)

		if inputIterators != nil && inputIterators.PipeOptions != nil {
			if inputIterators.PipeOptions.Name == src {
				inputIterators.PipeOptions.Format = format
				return WithPipelineIterator(inputIterators.PipeOptions)(cmd, inputIterators)
			}
		}

		if cmd.Flag(src) == nil {
			return "", nil, nil
		}

		value, err := cmd.Flags().GetString(src)
		if err != nil {
			return dst, value, err
		}

		if iter, ok := inputIterators.InputRef(cmd, src, value, format); ok {
			return dst, iter, nil
		}

		if cmd.Flags().Changed(src) {
			return dst, AnyString(applyFormatter(format, value)), err
		}

		return dst, applyFormatter(format, value), err
	}
}

func WithVersion(fallbackSrc string, opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {

		src, dst, format := UnpackGetterOptions("%s", opts...)

		if inputIterators != nil && inputIterators.PipeOptions != nil {
			if inputIterators.PipeOptions.Name == src {
				inputIterators.PipeOptions.Format = format
				return WithPipelineIterator(inputIterators.PipeOptions)(cmd, inputIterators)
			}
		}

		value, err := cmd.Flags().GetString(src)
		if err != nil {
			return dst, value, err
		}
		if iter, ok := inputIterators.InputRef(cmd, src, value, format); ok {
			return dst, iter, nil
		}
		if value == "" {
			if v, _ := cmd.Flags().GetString(fallbackSrc); v != "" {
				value = c8ydata.ExtractVersion(v)
			}
		}
		if value == "" {
			dst = ""
		}

		return dst, applyFormatter(format, value), err
	}
}

// WithStaticStringValue add a fixed string value
func WithStaticStringValue(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		if len(opts) < 2 {
			return "", nil, nil
		}
		return opts[0], AnyString(opts[1]), nil
	}
}

func WithStaticStringValue2(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		if len(opts) < 2 {
			return "", nil, nil
		}
		return opts[0], AnyString(opts[1]), nil
	}
}

// WithCustomStringValue add a custom string value with a custom transform function
func WithCustomStringValue(transform func([]byte) []byte, targetFunc func() string, opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {

		src, dst, format := UnpackGetterOptions("%s", opts...)

		if targetFunc != nil {
			if dstName := targetFunc(); dstName != "" {
				dst = dstName
			}
		}

		if inputIterators != nil && inputIterators.PipeOptions != nil {
			if inputIterators.PipeOptions.Name == src {
				if transform != nil {
					inputIterators.PipeOptions.Formatter = transform
				}

				if dst != "" {
					inputIterators.PipeOptions.Property = dst
				}
				inputIterators.PipeOptions.Format = format
				return WithPipelineIterator(inputIterators.PipeOptions)(cmd, inputIterators)
			}
		}

		value, err := cmd.Flags().GetString(src)
		if err != nil {
			return dst, value, err
		}
		if iter, ok := inputIterators.inputRefFunc(cmd, src, value, func(v string) (string, error) {
			v = applyFormatter(format, v)
			if transform != nil {
				v = string(transform([]byte(v)))
			}
			return v, nil
		}); ok {
			return dst, iter, nil
		}
		if value == "" {
			// don't assign the value anywhere
			dst = ""
		}
		outputValue := applyFormatter(format, value)
		if transform != nil {
			outputValue = string(transform([]byte(outputValue)))
		}
		return dst, outputValue, err
	}
}

// WithCustomStringSlice adds string  map values from cli arguments
func WithCustomStringSlice(valuesFunc func() ([]string, error), opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {

		_, dst, format := UnpackGetterOptions("%s", opts...)

		values, err := valuesFunc()
		if err != nil {
			return dst, values, err
		}
		if len(values) == 0 {
			// don't assign the value anywhere
			dst = ""
		}

		// Support setting multiple values for query parameters
		// e.g. foo=bar1&foo=bar2
		outputValues := make(map[string][]string)
		for _, v := range values {
			parts := strings.Split(v, ":")
			if len(parts) != 2 {
				parts = strings.SplitN(v, "=", 2)
				if len(parts) != 2 {
					continue
				}
			}
			key := strings.TrimSpace(parts[0])
			value := strings.TrimSpace(applyFormatter(format, parts[1]))
			if _, ok := outputValues[key]; !ok {
				outputValues[key] = make([]string, 0, 1)
			}
			outputValues[key] = append(outputValues[key], value)
		}

		return dst, outputValues, err
	}
}

// WithOverrideValue adds an options to override a value via cli arguments. Pipeline input is ignored if this value is present
// However if the argument refers to an existing file then the value will be ignored!
func WithOverrideValue(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {

		src, dst, format := UnpackGetterOptions("%s", opts...)

		value, err := cmd.Flags().GetString(src)
		if err != nil {
			fValue, fErr := GetFlagStringValues(cmd, src)
			if fErr != nil || len(fValue) == 0 {
				return dst, value, fErr
			}
			value = fValue[0]
			err = nil
		}
		// A `-`/`-.path` value reads from the shared input item per iteration
		// (e.g. `alarms create --device -.custom.id`). Skip it here and let the
		// paired WithStringValue getter resolve the reference — as the
		// high-precedence "override" getter, WithOverrideValue would otherwise
		// write the literal "-.custom.id" and shadow the resolved value (and
		// binding it here too would duplicate the input value).
		if inputIterators != nil {
			if _, ok := inputIterators.InputRef(cmd, src, value, format); ok {
				return "", "", nil
			}
		}
		if value == "" {
			// don't assign the value anywhere
			dst = ""
		}

		if isFile(value) {
			// ignore input files (they should be piped)
			return "", "", nil
		}

		return dst, applyFormatter(format, value), err
	}
}

// WithDeniedFileCheck fails when a value of the flag is a file in a location
// which the fileguard denies. A flag which sets a body property from a
// reference (e.g. --device) does not read a file, but v2.59.0 reported such a
// file as denied ("access to the file is denied: <file>"), so the value was not
// silently dropped.
func WithDeniedFileCheck(src string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		if cmd.Flag(src) == nil {
			return "", nil, nil
		}
		values, err := GetFlagStringValues(cmd, src)
		if err != nil {
			return "", nil, nil
		}
		for _, value := range values {
			if isFile(value) {
				if err := fileguard.Check(value); err != nil {
					return "", nil, err
				}
			}
		}
		return "", nil, nil
	}
}

func ShouldReadFromPipeline(v string) bool {
	return v == FlagReadFromPipeText || strings.HasPrefix(v, FlagReadFromPipeJSON)
}

// WithStringDefaultValue adds a string value from cli arguments
func WithStringDefaultValue(defaultValue string, opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {

		src, dst, format := UnpackGetterOptions("%s", opts...)
		var value string
		var err error

		if cmd.Flags().Changed(src) {
			value, err = cmd.Flags().GetString(src)
			if err == nil && !ShouldReadFromPipeline(value) {
				return dst, applyFormatter(format, value), err
			}
		}

		if inputIterators != nil && inputIterators.PipeOptions != nil {
			if inputIterators.PipeOptions.Name == src {
				inputIterators.PipeOptions.Format = format
				return WithPipelineIterator(inputIterators.PipeOptions)(cmd, inputIterators)
			}
		}

		if iter, ok := inputIterators.InputRef(cmd, src, value, format); ok {
			return dst, iter, nil
		}

		if defaultValue != "" {
			return dst, defaultValue, nil
		}
		return dst, applyFormatter(format, value), err
	}
}

// WithSliceRefValue binds a `-`/`-.path` input reference held by a string or
// string-slice flag into the body at dst, so a pipe-mapped value (e.g.
// `alarms create --device -.custom.id`) reaches the body before
// required-property validation runs. Literal flag values contribute nothing
// here — they are seeded by WithOverrideValue and, for multi-valued slices,
// applied per item by c8ystream's Resolver.ApplyOverrideSlice.
func WithSliceRefValue(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		src, dst, format := UnpackGetterOptions("%s", opts...)
		if cmd.Flag(src) == nil || inputIterators == nil {
			return "", nil, nil
		}
		values, err := GetFlagStringValues(cmd, src)
		if err != nil {
			return dst, nil, err
		}
		for _, value := range values {
			if iter, ok := inputIterators.InputRef(cmd, src, value, format); ok {
				return dst, iter, nil
			}
		}
		return "", nil, nil
	}
}

// WithStringSliceValues adds a string slice from cli arguments
func WithStringSliceValues(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {

		src, dst, format := UnpackGetterOptions("%s", opts...)

		values, err := cmd.Flags().GetStringSlice(src)
		if err != nil {
			return dst, values, err
		}
		if iter, ok := inputIterators.inputRefList(cmd, src, values, format); ok {
			return dst, iter, nil
		}

		nonEmptyValues := make([]string, 0)
		if len(values) > 0 {
			for _, value := range values {
				value = applyFormatter(format, value)
				if value != "" {
					nonEmptyValues = append(nonEmptyValues, value)
				}
			}
		}

		var overrideValue iterator.Iterator
		if len(nonEmptyValues) > 0 {
			overrideValue = iterator.NewSliceIterator(nonEmptyValues)
		}

		if inputIterators != nil && inputIterators.PipeOptions.Name == src {
			hasPipeSupport := inputIterators.PipeOptions.Name == src
			pipeIter, err := NewFlagWithPipeIterator(cmd, inputIterators.PipeOptions, hasPipeSupport)

			if err == iterator.ErrEmptyPipeInput && !inputIterators.PipeOptions.EmptyPipe {
				return inputIterators.PipeOptions.Property, nil, err
			}

			if err != nil || pipeIter == nil {
				return "", nil, err
			}

			if pipeIter.IsBound() {
				// Use infinite slice iterator so that the stdin can drive the iteration
				// but only if the other pipe iterator is bound, otherwise it would create an infinite loop!
				overrideValue = iterator.NewInfiniteSliceIterator(nonEmptyValues)
			}

			iter := iterator.NewOverrideIterator(pipeIter, overrideValue)
			return inputIterators.PipeOptions.Property, iter, nil
		}

		if len(nonEmptyValues) == 0 {
			return "", nonEmptyValues, nil
		}

		return dst, nonEmptyValues, err
	}
}

// WithStringSliceCSV adds a string slice as comma separated variables from cli arguments
func WithStringSliceCSV(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {

		src, dst, format := UnpackGetterOptions("%s", opts...)

		values, err := cmd.Flags().GetStringSlice(src)
		if err != nil {
			return dst, values, err
		}

		nonEmptyValues := make([]string, 0)
		if len(values) > 0 {
			for _, value := range values {
				value = applyFormatter(format, value)
				if value != "" {
					nonEmptyValues = append(nonEmptyValues, value)
				}
			}
		}
		return dst, strings.Join(nonEmptyValues, ","), err
	}
}

// WithIntValue adds a integer (int) value from cli arguments
func WithIntValue(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		src, dst, format := UnpackGetterOptions("", opts...)

		if inputIterators != nil {
			if inputIterators.PipeOptions.Name == src {
				inputIterators.PipeOptions.Format = format
				return WithPipelineIterator(inputIterators.PipeOptions)(cmd, inputIterators)
			}
		}

		value, err := cmd.Flags().GetInt(src)

		// Note: treat 0 values as non existent
		if value == 0 && !cmd.Flags().Changed(src) {
			return "", "", nil
		}
		return dst, value, err
	}
}

// WithFloatValue adds a float (float32) value from cli arguments
func WithFloatValue(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		src, dst, format := UnpackGetterOptions("", opts...)

		if inputIterators != nil {
			if inputIterators.PipeOptions.Name == src {
				inputIterators.PipeOptions.Format = format
				return WithPipelineIterator(inputIterators.PipeOptions)(cmd, inputIterators)
			}
		}

		// Note: only return if value has changed
		if !cmd.Flags().Changed(src) {
			return "", "", nil
		}

		value, err := cmd.Flags().GetFloat32(src)
		return dst, value, err
	}
}

// WithDuration adds a time.Duration value from cli arguments
func WithDuration(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		src, dst, format := UnpackGetterOptions("", opts...)

		if inputIterators != nil {
			if inputIterators.PipeOptions.Name == src {
				inputIterators.PipeOptions.Format = format
				return WithPipelineIterator(inputIterators.PipeOptions)(cmd, inputIterators)
			}
		}

		// Note: only return if value has changed
		if !cmd.Flags().Changed(src) {
			return "", "", nil
		}

		value, err := cmd.Flags().GetDuration(src)
		return dst, value, err
	}
}

// WithRelativeTimestamp adds a timestamp (string) value from cli arguments
func WithRelativeTimestamp(opts ...string) GetOption {
	return NewTimestampFromRelative(false, false, opts...)
}

func WithRelativeTimestampUTC(opts ...string) GetOption {
	return NewTimestampFromRelative(false, true, opts...)
}

// WithEncodedRelativeTimestamp adds a encoded timestamp (string) value from cli arguments
func WithEncodedRelativeTimestamp(opts ...string) GetOption {
	return NewTimestampFromRelative(true, false, opts...)
}

func WithEncodedRelativeTimestampUTC(opts ...string) GetOption {
	return NewTimestampFromRelative(true, true, opts...)
}

func NewTimestampFromRelative(encode bool, utc bool, opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		src, dst, format := UnpackGetterOptions("", opts...)
		value, err := cmd.Flags().GetString(src)

		// A `-`/`-.path` value reads the timestamp from the shared input item per
		// iteration (e.g. `alarms create --time -`), converting the relative value
		// just like a literal flag would. Mirrors WithStringValue's inputRef
		// handling, which the timestamp getter previously lacked.
		if iter, ok := inputIterators.inputRefFunc(cmd, src, value, func(v string) (string, error) {
			datetime, terr := timestamp.TryGetTimestamp(v, encode, utc)
			if terr != nil {
				datetime = v // leave a non-timestamp value untouched
			}
			if format != "" {
				return fmt.Sprintf(format, datetime), nil
			}
			return datetime, nil
		}); ok {
			return dst, iter, nil
		}

		if inputIterators != nil {
			if inputIterators.PipeOptions.Name == src {
				inputIterators.PipeOptions.Format = format
				inputIterators.PipeOptions.Formatter = func(b []byte) []byte {
					if datetime, err := timestamp.TryGetTimestamp(string(b), encode, utc); err == nil {
						if format != "" {
							return []byte(fmt.Sprintf(format, datetime))
						}
						return []byte(datetime)
					}
					if format != "" {
						return []byte(fmt.Sprintf(format, b))
					}
					return b
				}
				return WithPipelineIterator(inputIterators.PipeOptions)(cmd, inputIterators)
			}
		}

		if err != nil {
			return dst, value, err
		}

		value, err = cmd.Flags().GetString(src)
		if err != nil {
			return dst, value, err
		}

		// ignore empty values
		if value == "" {
			return "", value, err
		}

		// mark iterator as unbound, so it will not increment the input iterators
		return dst, iterator.NewRelativeTimeIterator(value, encode, utc, format), err
	}
}

// WithRelativeDate adds a date (only, no time) (string) value from cli arguments
func WithRelativeDate(encode bool, opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		src, dst, format := UnpackGetterOptions("", opts...)
		value, err := cmd.Flags().GetString(src)

		if iter, ok := inputIterators.inputRefFunc(cmd, src, value, func(v string) (string, error) {
			if datetime, terr := timestamp.TryGetDate(v, encode, format); terr == nil {
				v = datetime
			}
			return v, nil
		}); ok {
			return dst, iter, nil
		}

		if inputIterators != nil {
			if inputIterators.PipeOptions.Name == src {
				inputIterators.PipeOptions.Format = format
				inputIterators.PipeOptions.Formatter = func(b []byte) []byte {
					if datetime, err := timestamp.TryGetDate(string(b), encode, format); err == nil {
						if format != "" {
							return []byte(fmt.Sprintf(format, datetime))
						}
						return []byte(datetime)
					}
					if format != "" {
						return []byte(fmt.Sprintf(format, b))
					}
					return b
				}
				return WithPipelineIterator(inputIterators.PipeOptions)(cmd, inputIterators)
			}
		}

		if err != nil {
			return dst, value, err
		}

		value, err = cmd.Flags().GetString(src)
		if err != nil {
			return dst, value, err
		}

		// ignore empty values
		if value == "" {
			return "", value, err
		}

		// mark iterator as unbound, so it will not increment the input iterators
		return dst, iterator.NewRelativeDateIterator(value, encode, "2006-01-02", format), err
	}
}

// WithCertificateFile adds a PEM certificate file contents
func WithCertificateFile(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		src, dst, _ := UnpackGetterOptions("%s", opts...)

		value, err := cmd.Flags().GetString(src)

		if err != nil {
			return dst, value, err
		}

		if value == "" {
			return "", nil, nil
		}

		// Detect if a pem value or file is being passed
		if pemRaw, pemErr := base64.StdEncoding.DecodeString(value); pemErr == nil {
			_, certErr := x509.ParseCertificate([]byte(pemRaw))

			if certErr == nil {
				// Value is already set to the contents of the certificate
				return dst, value, nil
			}
		}

		if _, err := os.Stat(value); errors.Is(err, os.ErrNotExist) {
			return "", nil, fmt.Errorf("flag: %s. %w", src, err)
		}

		r, err := fileguard.ReadFile(value)

		if err != nil {
			return "", nil, fmt.Errorf("flag: %s. %w", src, err)
		}

		block, _ := pem.Decode(r)

		if block == nil || block.Type != "CERTIFICATE" {
			return "", nil, fmt.Errorf("failed to decode PEM block containing certificate")
		}

		_, err = x509.ParseCertificate(block.Bytes)
		if err != nil {
			log.Fatal(err)
		}

		value = base64.StdEncoding.EncodeToString(block.Bytes)

		return dst, value, err
	}
}

func applyFormatter(format string, value interface{}) string {
	if strings.Contains(format, "%") {
		if text, ok := value.(string); ok {
			return iterator.FormatValue(format, text)
		}
		return fmt.Sprintf(format, value)
	}
	// format is a fixed string
	return format
}

func UnpackGetterOptions(defaultFormat string, options ...string) (src string, dst string, formatter string) {
	formatter = defaultFormat

	if len(options) == 1 {
		src = options[0]
		dst = options[0]
	} else if len(options) == 2 {
		src = options[0]
		dst = options[1]
	} else if len(options) >= 3 {
		src = options[0]
		dst = options[1]
		if options[2] != "" {
			formatter = options[2]
		}
	}
	return
}

// FilePath is a string representation of a file path
type FilePath string

// WithFilePath adds a file path from cli arguments
func WithFilePath(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {

		src, dst, _ := UnpackGetterOptions("%s", opts...)

		value, err := cmd.Flags().GetString(src)
		if err != nil {
			return dst, value, err
		}

		return dst, FilePath(value), err
	}
}

// WithFileContentsAsString read the file contents and provide the value as a string
func WithFileContentsAsString(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		src, dst, _ := UnpackGetterOptions("%s", opts...)

		// Only try reading the file if the argument as been provided
		if !cmd.Flags().Changed(src) {
			return "", "", nil
		}

		value, err := cmd.Flags().GetString(src)
		if err != nil {
			return dst, value, err
		}
		// Ignore empty values
		if value == "" {
			return "", "", nil
		}
		file, err := fileguard.Open(value)

		if err != nil {
			return "", "", err
		}
		defer file.Close()

		contents, err := io.ReadAll(file)
		if err != nil {
			return "", "", err
		}

		return dst, string(contents), err
	}
}

// RawString raw string type
type RawString string

// AnyString string type which allows also empty values
type AnyString string

// WithDataValueAdvanced adds json or shorthand json parsing with additional option to strip the Cumulocity properties from the input
func WithDataValueAdvanced(stripCumulocityKeys bool, raw bool, opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {

		src, dst, _ := UnpackGetterOptions("%s", opts...)

		if !cmd.Flags().Changed(src) {
			return "", "", nil
		}

		values, err := cmd.Flags().GetStringArray(src)
		if err != nil {
			// Try to read from string instead
			if value, err := cmd.Flags().GetString(src); err != nil {
				return dst, value, err
			} else {
				values = append(values, value)
			}
		}

		if len(values) == 0 {
			return "", "", nil
		}

		if dst != "" && !raw && len(values) == 1 {
			// a property of the body, e.g. --customProperties -.customProperties
			if iter, ok := inputIterators.inputRefObject(cmd, src, values[0], stripCumulocityKeys); ok {
				return dst, iter, nil
			}
		}

		if raw {
			v, err := resolveContents(values[0])
			if err != nil {
				return dst, "", fmt.Errorf("flag: %s. %w", src, err)
			}
			return dst, RawString(v), nil
		}
		data := make(map[string]interface{})

		// Merge multiple data objects together
		for _, value := range values {
			v, err := resolveContents(value)
			if err != nil {
				return dst, "", fmt.Errorf("flag: %s. %w", src, err)
			}
			// json arrays are supported, but they can not be merged with other values
			if jsonUtilities.IsValidJSON([]byte(v)) && jsonUtilities.IsJSONArray([]byte(v)) {
				if len(values) > 1 {
					return dst, "", fmt.Errorf("invalid '%s' flag. A json array can only be used on its own, it can not be merged with other '%s' values. Hint: Use the 'template' flag to build more complex bodies", src, src)
				}
				items, err := parseDataArray(v, stripCumulocityKeys)
				if err != nil {
					return dst, "", fmt.Errorf("json error: %s parameter does not contain a valid json array. %w", src, err)
				}
				if dst != "" {
					// e.g. --operation '[...]' is set on its own body property
					return dst, items, nil
				}
				// The array replaces the whole body, so it is passed on as the base
				// template layer (json is valid jsonnet). A --template is then applied
				// on top of it, e.g. --template "[{c: 3}]" appends another item
				out, err := json.Marshal(items)
				if err != nil {
					return dst, "", err
				}
				return dst, DefaultTemplateString(out), nil
			}
			err = jsonUtilities.ParseJSON(v, data)
			if err != nil {
				return dst, "", fmt.Errorf("json error: %s parameter does not contain valid json or shorthand json. %w", src, err)
			}
		}

		if stripCumulocityKeys {
			c8ydata.RemoveCumulocityProperties(data, true)
		}
		return dst, data, nil
	}
}

// parseDataArray parses a json array given on a data flag. Cumulocity properties
// are removed from object items in the same way as when a json object is given
func parseDataArray(v string, stripCumulocityKeys bool) ([]interface{}, error) {
	items := []interface{}{}
	decoder := json.NewDecoder(strings.NewReader(v))
	decoder.UseNumber() // keep large numbers as-is
	if err := decoder.Decode(&items); err != nil {
		return nil, err
	}
	if stripCumulocityKeys {
		for _, item := range items {
			if obj, ok := item.(map[string]interface{}); ok {
				c8ydata.RemoveCumulocityProperties(obj, true)
			}
		}
	}
	return items, nil
}

// WithCumulocityQuery build a Cumulocity Query Expression
func WithCumulocityQuery(queryOptions []GetOption, opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {

		_, dst, _ := UnpackGetterOptions("%s", opts...)

		queryIterator := c8yquery.NewCumulocityQueryIterator()

		if templateValue, templateErr := cmd.Flags().GetString("queryTemplate"); templateErr == nil && templateValue != "" {
			queryIterator.QueryTemplate = templateValue
			if iter, ok := inputIterators.inputRefFunc(cmd, "queryTemplate", templateValue, func(v string) (string, error) {
				if v == "" {
					// the query would be left out
					return "", cmderrors.ErrNoMatchesFound
				}
				return v, nil
			}); ok {
				queryIterator.QueryTemplateInput = iter
			}
		}

		for _, currentOpt := range queryOptions {

			iDst, iValue, iErr := currentOpt(cmd, inputIterators)

			if iErr != nil {
				return "", nil, iErr
			}

			if iDst != "" {
				queryIterator.AddFilterPart(iDst, iValue)
			}
		}

		if v, err := cmd.Flags().GetString("orderBy"); err == nil {
			if iter, ok := inputIterators.InputRef(cmd, "orderBy", v, ""); ok {
				queryIterator.OrderByInput = iter
			} else if v != "" {
				queryIterator.AddOrderPart(v)
			}
		}

		return dst, queryIterator, nil
	}
}

func WithDataFlagValue() GetOption {
	return WithDataValueAdvanced(true, false, FlagDataName, "")
}

func WithDataValue(opts ...string) GetOption {
	return WithDataValueAdvanced(true, false, opts...)
}

func WithInventoryChildType(opts ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {

		src, dst, format := UnpackGetterOptions("%s", opts...)
		value, err := cmd.Flags().GetString(src)
		if err != nil {
			return "", nil, err
		}

		validator := func(input string) error {
			v := strings.ToLower(applyFormatter(format, input))

			validValues := []string{
				"asset",
				"device",
				"addition",
			}

			isValid := false
			for _, iValue := range validValues {
				if iValue == v {
					isValid = true
					break
				}
			}
			if !isValid {
				return fmt.Errorf("invalid value. %s only accepts %s", src, strings.Join(validValues, ","))
			}
			return nil
		}

		formatter := func(input string) string {
			v := strings.ToLower(applyFormatter(format, input))
			if v == "" {
				return ""
			}
			output := "child" + strings.ToUpper(v[0:1]) + v[1:] + "s"
			return output

		}

		if inputIterators != nil && inputIterators.PipeOptions != nil {
			if inputIterators.PipeOptions.Name == src {
				inputIterators.PipeOptions.Validator = func(b []byte) error {
					return validator(string(b))
				}
				inputIterators.PipeOptions.Formatter = func(b []byte) []byte {
					return []byte(formatter(string(b)))
				}

				if dst != "" {
					inputIterators.PipeOptions.Property = dst
				}
				inputIterators.PipeOptions.Format = format
				return WithPipelineIterator(inputIterators.PipeOptions)(cmd, inputIterators)
			}
		}

		if err := validator(value); err != nil {
			return "", nil, err
		}

		return dst, formatter(value), nil
	}
}

type DefaultTemplateString string
type RequiredTemplateString string

func WithTemplateString(value string, applyLast bool) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		if applyLast {
			return "", RequiredTemplateString(value), nil
		}
		return "", DefaultTemplateString(value), nil
	}
}

func WithDefaultTemplateString(value string) GetOption {
	return WithTemplateString(value, false)
}

func WithRequiredTemplateString(value string) GetOption {
	return WithTemplateString(value, true)
}

type RequiredKeys []string

func WithRequiredProperties(values ...string) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		return "", RequiredKeys(values), nil

	}
}

type PipelineOptions struct {
	Name        string              `json:"name"`
	Required    bool                `json:"required"`
	EmptyPipe   bool                `json:"allowEmptyPipe"`
	Disabled    bool                `json:"disabled"`
	Property    string              `json:"property"`
	Aliases     []string            `json:"aliases"`
	IsID        bool                `json:"isID"`
	Values      []string            `json:"values"`
	Mode        stream.Mode         `json:"mode"`
	Validator   iterator.Validator  `json:"-"`
	Formatter   func([]byte) []byte `json:"-"`
	Format      string              `json:"-"`
	InputFilter func([]byte) bool   `json:"-"`
	PostActions []Action            `json:"-"`

	// Source, when set, supplies the pipeline values instead of stdin or the
	// flag's own values. A command whose input is read once by another driver
	// (e.g. the c8ystream Runner) sets it to an iterator which yields the
	// current item's value, so the flag getters bound to the pipeline read
	// that value instead of reading stdin a second time.
	Source iterator.Iterator `json:"-"`
}

// WithPipelineIterator adds pipeline support from cli arguments
func WithPipelineIterator(opts *PipelineOptions) GetOption {
	return func(cmd *cobra.Command, inputIterators *RequestInputIterators) (string, interface{}, error) {
		iter, err := NewFlagWithPipeIterator(cmd, opts, true)
		if iter == nil {
			return "", iter, err
		}
		return opts.Property, iter, err
	}
}

// RequestInputIterators contains all request input iterators
type RequestInputIterators struct {
	Total       int
	Path        *StringTemplate
	Body        *mapbuilder.MapBuilder
	Query       *QueryTemplate
	PipeOptions *PipelineOptions

	// InputCursor, when set, enables `-`/`-.path` flag values to resolve from
	// a single shared input item rather than the legacy single-flag pipe
	// binding, so several flags can read the same piped item. Set by the
	// streamer's input source; nil for legacy commands.
	InputCursor *iterator.InputCursor
}

// InputRef returns an input-reference iterator for the flag value when an
// input cursor is active and value is a `-`/`-.path` reference. The second
// result reports whether the value was an input reference.
func (r *RequestInputIterators) InputRef(cmd *cobra.Command, name, value, format string) (iterator.Iterator, bool) {
	return r.inputRefFunc(cmd, name, value, func(v string) (string, error) {
		if v == "" || format == "" {
			return v, nil
		}
		return iterator.FormatValue(format, v), nil
	})
}

// inputRefFunc is InputRef with a function which is applied to the value.
func (r *RequestInputIterators) inputRefFunc(cmd *cobra.Command, name, value string, fn func(string) (string, error)) (iterator.Iterator, bool) {
	if r == nil || r.InputCursor == nil {
		return nil, false
	}
	path, ok := iterator.InputReference(value)
	if !ok {
		return nil, false
	}
	return iterator.NewInputRefFuncIterator(r.InputCursor, value, ReferenceProperties(cmd, name, path), func(v string) (string, error) {
		if err := checkFilterValue(cmd, name, v); err != nil {
			return "", err
		}
		return fn(v)
	}), true
}

// inputRefList returns the iterator of a list flag of the body which refers to
// the input (e.g. --tag -.tag), and false when it does not. A list of the input
// gives all of its items. An item without a value is an error, as for the other
// list flags.
func (r *RequestInputIterators) inputRefList(cmd *cobra.Command, name string, values []string, format string) (iterator.Iterator, bool) {
	if r == nil || r.InputCursor == nil || !slices.ContainsFunc(values, IsRuntimePipelineProperty) {
		return nil, false
	}
	return iterator.NewInputJSONIterator(r.InputCursor, func() ([]byte, error) {
		items := []string{}
		for _, value := range values {
			resolved, err := r.inputRefValues(cmd, name, value)
			if err != nil {
				return nil, err
			}
			for _, item := range resolved {
				if item = applyFormatter(format, item); item != "" {
					items = append(items, item)
				}
			}
		}
		return json.Marshal(items)
	}), true
}

// inputRefValues returns the values which one value of a list flag stands for.
func (r *RequestInputIterators) inputRefValues(cmd *cobra.Command, name, value string) ([]string, error) {
	path, ok := iterator.InputReference(value)
	if !ok || !r.InputCursor.HasInput() {
		return []string{value}, nil
	}
	input, ok := iterator.InputValue(r.InputCursor.Raw(), ReferenceProperties(cmd, name, path))
	if !ok {
		return nil, cmderrors.ErrNoMatchesFound
	}
	items := InputList(input)
	if len(items) == 0 {
		return nil, cmderrors.ErrNoMatchesFound
	}
	return items, nil
}

// InputList returns the values which a value of the input has for a list flag:
// the items of a JSON list, else the value itself. An empty value and null have
// none.
func InputList(value string) []string {
	if value == "" || value == "null" {
		return nil
	}
	list := gjson.Parse(value)
	if !gjson.Valid(value) || !list.IsArray() {
		return []string{value}
	}
	items := []string{}
	for _, item := range list.Array() {
		items = append(items, item.String())
	}
	return items
}

// inputRefObject returns the iterator of a flag with an object (e.g.
// --customProperties) which refers to the input, and false when it does not. The
// value of the input is an object, or the text which the flag takes ("a=1"). It
// is never the path of a file, as it is not typed by the user.
func (r *RequestInputIterators) inputRefObject(cmd *cobra.Command, name, reference string, stripCumulocityKeys bool) (iterator.Iterator, bool) {
	if r == nil || r.InputCursor == nil {
		return nil, false
	}
	path, ok := iterator.InputReference(reference)
	if !ok {
		return nil, false
	}
	return iterator.NewInputJSONIterator(r.InputCursor, func() ([]byte, error) {
		value := reference
		if r.InputCursor.HasInput() {
			if value, ok = iterator.InputValue(r.InputCursor.Raw(), ReferenceProperties(cmd, name, path)); !ok {
				return nil, iterator.ErrNoInputValue
			}
		}
		data := make(map[string]interface{})
		if err := jsonUtilities.ParseJSON(value, data); err != nil {
			return nil, cmderrors.NewUserError(fmt.Sprintf("json error: %s parameter does not contain valid json or shorthand json. %s", name, err))
		}
		if stripCumulocityKeys {
			c8ydata.RemoveCumulocityProperties(data, true)
		}
		return json.Marshal(data)
	}), true
}

// checkFilterValue refuses an empty value of the input for a strict filter, which
// would be left out of the request.
func checkFilterValue(cmd *cobra.Command, name, value string) error {
	if value == "" && IsStrictFilter(cmd, name) {
		return cmderrors.ErrNoMatchesFound
	}
	return nil
}
