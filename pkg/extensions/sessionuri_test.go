package extensions

import (
	"testing"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"
)

func uriProvider(extension, name string, schemes ...string) InstalledSessionProvider {
	return InstalledSessionProvider{
		Extension: &ExtensionMock{NameFunc: func() string { return extension }},
		Provider:  SessionProvider{Name: name, Schemes: schemes},
	}
}

func TestResolveSessionURI(t *testing.T) {
	providers := []InstalledSessionProvider{
		uriProvider("session-bitwarden", "bitwarden"),
		uriProvider("session-1password", "onepassword", "op"),
	}
	for uri, want := range map[string]string{
		"bitwarden://1":         "session-bitwarden/bitwarden",
		"op://vault/item?a=b:c": "session-1password/onepassword",
		"OP://vault/item":       "session-1password/onepassword",
	} {
		got, err := ResolveSessionURI(providers, uri)
		require.NoError(t, err, uri)
		assert.Equal(t, want, got.Ref())
	}

	// the name is no scheme when the provider declares its own
	_, err := ResolveSessionURI(providers, "onepassword://1")
	assert.ErrorIs(t, err, ErrUnknownSessionProvider)
	assert.ErrorContains(t, err, "bitwarden://, op://")

	_, err = ResolveSessionURI(append(providers, uriProvider("other", "op")), "op://vault/item")
	assert.ErrorIs(t, err, ErrAmbiguousSessionProvider)
}

func TestSessionProviderSchemes(t *testing.T) {
	manifest := &Manifest{Binary: &BinarySpec{}, SessionProviders: []SessionProvider{
		{Name: "vault", Schemes: []string{"vlt", "file", "https", "Not Valid"}},
	}}
	providers, warnings := manifest.ValidSessionProviders()
	require.Len(t, providers, 1)
	assert.Equal(t, []string{"vlt"}, providers[0].URISchemes())
	assert.Len(t, warnings, 3)
}
