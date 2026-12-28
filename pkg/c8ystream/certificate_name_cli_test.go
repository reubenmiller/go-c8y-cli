package c8ystream_test

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/base64"
	"encoding/json"
	"encoding/pem"
	"io"
	"math/big"
	"net/http"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
)

// certificateDER returns a self-signed certificate with the given subject.
func certificateDER(t *testing.T, subject pkix.Name) []byte {
	t.Helper()
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	template := &x509.Certificate{SerialNumber: big.NewInt(1), Subject: subject, NotAfter: time.Now().Add(time.Hour)}
	der, err := x509.CreateCertificate(rand.Reader, template, template, &key.PublicKey, key)
	if err != nil {
		t.Fatal(err)
	}
	return der
}

// The name of a certificate is its Common Name when nothing else gives a name.
func TestCertificateNameFromCommonName(t *testing.T) {
	c := newCLI(t)
	type certificate struct{ Name, CertInPemFormat string }
	var sent []certificate
	c.serve(t, func(w http.ResponseWriter, r *http.Request) {
		var body certificate
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		sent = append(sent, body)
		w.WriteHeader(http.StatusCreated)
		_, _ = io.WriteString(w, `{"fingerprint":"a"}`)
	})

	const commonName = `my "device", ü`
	leaf := certificateDER(t, pkix.Name{CommonName: commonName, Organization: []string{"org"}})
	ca := certificateDER(t, pkix.Name{CommonName: "ca"})
	unnamed := certificateDER(t, pkix.Name{Organization: []string{"org"}})
	leafText, unnamedText := base64.StdEncoding.EncodeToString(leaf), base64.StdEncoding.EncodeToString(unnamed)

	dir := t.TempDir()
	write := func(name string, certs ...[]byte) string {
		var data []byte
		for _, der := range certs {
			data = append(data, pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})...)
		}
		path := filepath.Join(dir, name)
		if err := os.WriteFile(path, data, 0o600); err != nil {
			t.Fatal(err)
		}
		return path
	}
	leafFile, chainFile, unnamedFile := write("leaf.pem", leaf), write("chain.pem", leaf, ca), write("unnamed.pem", unnamed)
	leafPEM, err := json.Marshal(string(pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: leaf})))
	if err != nil {
		t.Fatal(err)
	}

	cases := map[string]struct {
		stdin string
		args  []string
		want  []string // the names which are sent
	}{
		"file":                    {noPipe, []string{"--file", leafFile}, []string{commonName}},
		"chain":                   {noPipe, []string{"--file", chainFile}, []string{commonName}},
		"empty --name":            {noPipe, []string{"--file", leafFile, "--name", ""}, []string{commonName}},
		"base64 in --data":        {noPipe, []string{"--data", `{"certInPemFormat":"` + leafText + `"}`}, []string{commonName}},
		"base64 in --template":    {noPipe, []string{"--template", `{certInPemFormat: "` + leafText + `"}`}, []string{commonName}},
		"pem in --template":       {noPipe, []string{"--template", `{certInPemFormat: ` + string(leafPEM) + `}`}, []string{commonName}},
		"--name":                  {noPipe, []string{"--file", leafFile, "--name", "a"}, []string{"a"}},
		"name in --data":          {noPipe, []string{"--file", leafFile, "--data", "name=a"}, []string{"a"}},
		"name in --template":      {noPipe, []string{"--file", leafFile, "--template", `{name: "a"}`}, []string{"a"}},
		"piped names":             {"a\nb\n", []string{"--file", leafFile}, []string{"a", "b"}},
		"piped objects":           {`{"name":"a"}` + "\n" + `{"name":"b"}` + "\n", []string{"--file", leafFile}, []string{"a", "b"}},
		"no CN but --name":        {noPipe, []string{"--file", unnamedFile, "--name", "a"}, []string{"a"}},
		"copy keeps the names":    {`{"name":"a","certInPemFormat":"` + leafText + `"}` + "\n" + `{"name":"b","certInPemFormat":"` + unnamedText + `"}` + "\n", []string{"--template", "input.value"}, []string{"a", "b"}},
		"piped without a name":    {`{"certInPemFormat":"` + leafText + `"}` + "\n", []string{"--template", "input.value"}, []string{commonName}},
		"--name replaces a piped": {`{"name":"a","certInPemFormat":"` + leafText + `"}` + "\n", []string{"--template", "input.value", "--name", "b"}, []string{"b"}},
	}
	command := []string{"devicemanagement", "certificates", "create", "--force", "--workers", "1"}
	for name, tc := range cases {
		t.Run(name, func(t *testing.T) {
			sent = nil
			_, code, message, _ := c.run(t, tc.stdin, slices.Concat(command, tc.args)...)
			if code != cmderrors.ExitOK {
				t.Fatalf("exit code %d: %s", code, message)
			}
			names := []string{}
			for _, cert := range sent {
				names = append(names, cert.Name)
			}
			if !slices.Equal(names, tc.want) {
				t.Errorf("names: got %q, want %q", names, tc.want)
			}
			if name == "chain" && sent[0].CertInPemFormat != leafText {
				t.Error("the name is not the one of the certificate which is sent")
			}
		})
	}

	failures := map[string]struct {
		args []string
		want []string // parts of the error
	}{
		"no CN":               {[]string{"--file", unnamedFile}, []string{"no Common Name", "O=org", "--name"}},
		"invalid certificate": {[]string{"--data", "certInPemFormat=abc"}, []string{"invalid certificate", "--name"}},
		"no certificate":      {nil, []string{"missing required properties: certInPemFormat"}},
	}
	for name, tc := range failures {
		t.Run(name, func(t *testing.T) {
			_, code, message, requests := c.run(t, noPipe, slices.Concat(command, tc.args)...)
			if code != cmderrors.ExitUserError || len(requests) > 0 {
				t.Errorf("exit code %d, requests %q", code, requests)
			}
			for _, part := range tc.want {
				if !strings.Contains(message, part) {
					t.Errorf("error %q does not contain %q", message, part)
				}
			}
		})
	}

	t.Run("dry run", func(t *testing.T) {
		out, code, message, requests := c.run(t, noPipe, slices.Concat(command, []string{"--file", leafFile, "--dry", "--dryFormat", "json"})...)
		var request struct{ Body certificate }
		if err := json.Unmarshal([]byte(out), &request); err != nil {
			t.Fatalf("%v (exit code %d: %s)", err, code, message)
		}
		if request.Body.Name != commonName || len(requests) > 0 {
			t.Errorf("name %q, requests %q", request.Body.Name, requests)
		}
	})
}
