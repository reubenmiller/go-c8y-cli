package powershell

import (
	"os/exec"
	"testing"
)

// PowerShell (and the PowerShell Gallery) only accept letters and digits in the pre-release part
// of a module version, so the dots of a tag must not get into the manifest.
func TestResolveVersion(t *testing.T) {
	tests := []struct {
		tag        string
		version    string
		prerelease string
	}{
		{tag: "v2.61.0", version: "2.61.0"},
		{tag: "v3.0.0-beta.1", version: "3.0.0", prerelease: "beta1"},
		{tag: "v3.0.0-beta.10", version: "3.0.0", prerelease: "beta10"},
		{tag: "v3.0.0-rc1", version: "3.0.0", prerelease: "rc1"},
	}
	for _, tt := range tests {
		t.Run(tt.tag, func(t *testing.T) {
			dir := t.TempDir()
			for _, args := range [][]string{
				{"init", "-q"},
				{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "commit.gpgsign=false", "commit", "-q", "--allow-empty", "-m", "test"},
				{"-c", "user.name=test", "-c", "user.email=test@example.com", "-c", "tag.gpgsign=false", "tag", "-a", tt.tag, "-m", tt.tag},
			} {
				cmd := exec.Command("git", args...)
				cmd.Dir = dir
				if out, err := cmd.CombinedOutput(); err != nil {
					t.Fatalf("git %v: %v\n%s", args, err, out)
				}
			}

			got, err := ResolveVersion(dir)
			if err != nil {
				t.Fatal(err)
			}
			want := GitVersion{Version: tt.version, Prerelease: tt.prerelease, IsPrerelease: tt.prerelease != ""}
			if got != want {
				t.Errorf("got %+v, want %+v", got, want)
			}
		})
	}
}
