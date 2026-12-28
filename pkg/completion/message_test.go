package completion

import (
	"bytes"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	apiv2 "github.com/reubenmiller/go-c8y/v2/pkg/c8y/api"
	"github.com/spf13/cobra"
)

// A completion which fails shows a message. The shell would insert a value.
func TestFailedCompletionIsNoValue(t *testing.T) {
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusForbidden)
		fmt.Fprint(w, `{"error":"security/Forbidden","message":"Access is denied"}`)
	}))
	defer srv.Close()
	forbidden := func() (*apiv2.Client, error) {
		return apiv2.NewClient(apiv2.ClientOptions{BaseURL: srv.URL})
	}
	noSession := func() (*apiv2.Client, error) { return nil, errors.New("no session is set") }

	options := map[string]func(ClientFunc) Option{
		"application":          func(c ClientFunc) Option { return WithApplication("value", c) },
		"applicationContext":   func(c ClientFunc) Option { return WithApplicationContext("value", c) },
		"hostedApplication":    func(c ClientFunc) Option { return WithHostedApplication("value", c) },
		"applicationVersions":  func(c ClientFunc) Option { return WithApplicationWithVersions("value", c) },
		"microservice":         func(c ClientFunc) Option { return WithMicroservice("value", c) },
		"microserviceLoggers":  func(c ClientFunc) Option { return WithMicroserviceLoggers("value", "other", c) },
		"microserviceInstance": func(c ClientFunc) Option { return WithMicroserviceInstance("value", "other", c) },
		"deviceCertificate":    func(c ClientFunc) Option { return WithDeviceCertificate("value", c) },
		"configuration":        func(c ClientFunc) Option { return WithConfiguration("value", c) },
		"device":               func(c ClientFunc) Option { return WithDevice("value", c) },
		"agent":                func(c ClientFunc) Option { return WithAgent("value", c) },
		"deviceProfile":        func(c ClientFunc) Option { return WithDeviceProfile("value", c) },
		"deviceService":        func(c ClientFunc) Option { return WithDeviceService("value", "other", c) },
		"deviceGroup":          func(c ClientFunc) Option { return WithDeviceGroup("value", c) },
		"rootDeviceGroup":      func(c ClientFunc) Option { return WithRootDeviceGroup("value", c) },
		"registration":         func(c ClientFunc) Option { return WithDeviceRegistrationRequest("value", c) },
		"feature":              func(c ClientFunc) Option { return WithFeature("value", c) },
		"firmware":             func(c ClientFunc) Option { return WithFirmware("value", c) },
		"firmwareVersion":      func(c ClientFunc) Option { return WithFirmwareVersion("value", "other", c) },
		"firmwarePatch":        func(c ClientFunc) Option { return WithFirmwarePatch("value", "other", c) },
		"measurementSeries":    func(c ClientFunc) Option { return WithDeviceMeasurementSeries("value", "other", c) },
		"subscriptionName":     func(c ClientFunc) Option { return WithNotification2SubscriptionName("value", c) },
		"subscriptionId":       func(c ClientFunc) Option { return WithNotification2SubscriptionId("value", c) },
		"remoteAccess":         func(c ClientFunc) Option { return WithRemoteAccessConfiguration("value", "other", c) },
		"passthrough":          func(c ClientFunc) Option { return WithRemoteAccessPassthroughConfiguration("value", "other", c) },
		"userRole":             func(c ClientFunc) Option { return WithUserRole("value", c) },
		"smartGroup":           func(c ClientFunc) Option { return WithSmartGroup("value", c) },
		"software":             func(c ClientFunc) Option { return WithSoftware("value", c) },
		"softwareVersion":      func(c ClientFunc) Option { return WithSoftwareVersion("value", "other", c) },
		"systemOptionCategory": func(c ClientFunc) Option { return WithSystemOptionCategory("value", c) },
		"systemOptionKey":      func(c ClientFunc) Option { return WithSystemOptionKey("value", "other", c) },
		"tenantID":             func(c ClientFunc) Option { return WithTenantID("value", c) },
		"tenantOptionCategory": func(c ClientFunc) Option { return WithTenantOptionCategory("value", c) },
		"tenantOptionKey":      func(c ClientFunc) Option { return WithTenantOptionKey("value", "other", c) },
		"uiPlugin":             func(c ClientFunc) Option { return WithUIPlugin("value", c) },
		"uiPluginVersions":     func(c ClientFunc) Option { return WithUIPluginWithVersions("value", c) },
		"uiPluginVersion":      func(c ClientFunc) Option { return WithUIPluginVersion("value", "other", c) },
		"user":                 func(c ClientFunc) Option { return WithUser("value", c) },
		"userGroup":            func(c ClientFunc) Option { return WithUserGroup("value", c) },
	}
	for name, option := range options {
		for kind, client := range map[string]ClientFunc{"forbidden": forbidden, "noSession": noSession} {
			for _, other := range []string{"", "1", "name1"} {
				t.Run(name+"/"+kind+"/"+other, func(t *testing.T) {
					root := &cobra.Command{Use: "c8y"}
					cmd := &cobra.Command{Use: "list", Run: func(*cobra.Command, []string) {}}
					cmd.Flags().StringSlice("value", []string{""}, "")
					cmd.Flags().StringSlice("other", []string{""}, "")
					WithOptions(cmd, option(client))
					root.AddCommand(cmd)
					out := &bytes.Buffer{}
					root.SetOut(out)
					root.SetErr(&bytes.Buffer{})
					args := []string{cobra.ShellCompRequestCmd, "list"}
					if other != "" {
						args = append(args, "--other", other)
					}
					root.SetArgs(append(args, "--value", ""))
					if err := root.Execute(); err != nil {
						t.Fatal(err)
					}
					lines := strings.Split(strings.TrimSpace(out.String()), "\n")
					for _, line := range lines[:len(lines)-1] {
						if !strings.HasPrefix(line, "_activeHelp_ ") {
							t.Errorf("offers the value %q", line)
						}
					}
					// without the right to list tenants the current one is offered, and
					// instances need a microservice
					silent := (name == "tenantID" && kind == "forbidden") || (name == "microserviceInstance" && other == "")
					if len(lines) < 2 && !silent {
						t.Errorf("no message: %q", out)
					}
				})
			}
		}
	}
}
