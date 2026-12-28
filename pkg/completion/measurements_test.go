package completion

import (
	"bytes"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/spf13/cobra"
)

func TestDeviceMeasurementSeries(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		switch r.URL.Path {
		case "/inventory/managedObjects/1/supportedSeries":
			fmt.Fprint(w, `{"c8y_SupportedSeries":["c8y_Temperature.T","c8y_Env.hum","c8y_Env.temp"]}`)
		case "/inventory/managedObjects/2/supportedSeries":
			fmt.Fprint(w, `{"c8y_SupportedSeries":[]}`)
		case "/inventory/managedObjects":
			if strings.Contains(r.URL.Query().Get("query"), "'dev01'") {
				fmt.Fprint(w, `{"managedObjects":[{"id":"1","name":"dev01"}]}`)
			} else {
				fmt.Fprint(w, `{"managedObjects":[]}`)
			}
		default:
			w.WriteHeader(http.StatusNotFound)
			fmt.Fprint(w, `{"error":"inventory/Not Found","message":"no such device"}`)
		}
	}))
	defer srv.Close()

	client := func() (*apiv2.Client, error) {
		return apiv2.NewClient(apiv2.ClientOptions{BaseURL: srv.URL})
	}

	cases := []struct {
		args string
		want string // values separated by a space, or a part of the message
	}{
		{"--device|1|--series|", "c8y_Temperature.T c8y_Env.hum c8y_Env.temp"},
		{"--device|dev01|--series|", "c8y_Temperature.T c8y_Env.hum c8y_Env.temp"},
		{"--device|dev01|--series|c8y_E", "c8y_Env.hum c8y_Env.temp"},
		{"--device|dev01|--series|hum", "c8y_Env.hum"},
		{"--device|dev01|--series|other", ""},
		{"--device|dev01|--series=c8y_T", "c8y_Temperature.T"},
		// the values which are already given are not offered again
		{"--device|1|--series|c8y_Env.hum|--series|", "c8y_Temperature.T c8y_Env.temp"},
		{"--device|1|--series|c8y_Env.hum,", "c8y_Env.hum,c8y_Temperature.T c8y_Env.hum,c8y_Env.temp"},
		{"--device|1|--series|c8y_Env.hum,c8y_E", "c8y_Env.hum,c8y_Env.temp"},

		{"--device|1|--type|", "c8y_Temperature c8y_Env"},
		{"--device|1|--type|c8y_E", "c8y_Env"},
		{"--device|1|--name|", "T hum temp"},
		{"--device|1|--type|c8y_Env|--name|", "hum temp"},
		{"--device|1|--type|c8y_Env|--name|t", "temp"},

		{"--series|", "_activeHelp_ add --device before this flag"},
		{"--device||--series|", "_activeHelp_ add --device before this flag"},
		{"--device|2|--series|", `_activeHelp_ device "2" has no measurement series`},
		{"--device|nope|--series|", `_activeHelp_ device "nope" not found`},
		{"--device|3|--series|", "no such device"},
	}
	for _, tc := range cases {
		t.Run(tc.args, func(t *testing.T) {
			root := &cobra.Command{Use: "c8y"}
			cmd := &cobra.Command{Use: "list", Run: func(*cobra.Command, []string) {}}
			cmd.Flags().StringSlice("device", []string{""}, "")
			cmd.Flags().StringSlice("series", []string{""}, "")
			cmd.Flags().String("type", "", "")
			cmd.Flags().String("name", "", "")
			WithOptions(cmd,
				WithDeviceMeasurementSeries("series", "device", client),
				WithDeviceMeasurementValueFragmentType("type", "device", client),
				WithDeviceMeasurementValueFragmentSeries("name", "device", "type", client),
			)
			root.AddCommand(cmd)
			out := &bytes.Buffer{}
			root.SetOut(out)
			root.SetErr(&bytes.Buffer{})
			root.SetArgs(append([]string{cobra.ShellCompRequestCmd, "list"}, strings.Split(tc.args, "|")...))
			if err := root.Execute(); err != nil {
				t.Fatal(err)
			}
			// the shell must not offer files instead
			got, ok := strings.CutSuffix(strings.TrimSpace(out.String()), fmt.Sprintf(":%d", cobra.ShellCompDirectiveNoFileComp))
			if !ok {
				t.Errorf("wrong directive: %q", out)
			}
			got = strings.Join(strings.Split(strings.TrimSpace(got), "\n"), " ")
			message := strings.HasPrefix(got, "_activeHelp_")
			if got != tc.want && !(message && tc.want != "" && strings.Contains(got, tc.want)) {
				t.Errorf("got %q, want %q", got, tc.want)
			}
		})
	}
}
