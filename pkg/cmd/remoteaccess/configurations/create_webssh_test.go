package configurations

import "testing"

func TestWithKeyPair(t *testing.T) {
	for _, tc := range []struct{ body, want string }{
		{`{"credentialsType":"USER_PASS","privateKey":"k"}`, `{"credentialsType":"KEY_PAIR","privateKey":"k"}`},
		{`{"credentialsType":"USER_PASS","privateKey":"k","password":""}`, `{"credentialsType":"KEY_PAIR","privateKey":"k","password":""}`},
		// a password is what USER_PASS needs
		{`{"credentialsType":"USER_PASS","privateKey":"k","password":"p"}`, ""},
		{`{"credentialsType":"USER_PASS","password":"p"}`, ""},
		{`{"credentialsType":"USER_PASS"}`, ""},
		{`{"credentialsType":"USER_PASS","publicKey":"k"}`, ""},
		// the type of a template
		{`{"credentialsType":"CERTIFICATE","privateKey":"k"}`, ""},
	} {
		want := tc.want
		if want == "" {
			want = tc.body
		}
		got, err := withKeyPair([]byte(tc.body))
		if err != nil || string(got) != want {
			t.Errorf("%s: got %s, %v, want %s", tc.body, got, err, want)
		}
	}
}
