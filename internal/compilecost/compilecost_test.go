// Package compilecost guards the compile cost of the command packages.
//
// Every command package names *api.Client through the factory, and the Go
// compiler compiles every method of every generic type reachable from it
// again in the package that uses it (see pkg/c8y/internal/compilecost in
// go-c8y). The SDK has a test for that, but it cannot see CLI code which names
// more SDK generics, or a CLI pin which skips the SDK test. This test counts
// the functions of one representative command package and fails when the count
// is over the budget.
package compilecost

import (
	"io/fs"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// budget is the most functions pkg/cmd/alarms may contain: the count measured
// when it was set plus 5%. Raise it only for a deliberate change and say why in
// the pull request, in a line below.
//
// History: 3,098 functions with Go 1.27.0 and go-c8y round 5 PR 5a (thin generic
// methods); budget 3,253 (the count plus 5%). Before PR 5a the package had
// 4,168 functions. 2,309 functions after go-c8y round 5 PR 5b (six methods of
// op.Result removed or made op functions); budget 2,424 (the count plus 5%).
const budget = 2424

// package under test: names *api.Client through the factory like every
// command package.
const pkg = "github.com/reubenmiller/go-c8y-cli/v2/pkg/cmd/alarms"

func TestCommandPackageFunctionBudget(t *testing.T) {
	if testing.Short() {
		t.Skip("compiles a command package and the SDK")
	}
	statModule(t)
	out, err := exec.Command("go", "list", "-export", "-f", "{{.Export}}", pkg).Output()
	if err != nil {
		t.Fatalf("go list: %v", err)
	}
	export := strings.TrimSpace(string(out))
	nm, err := exec.Command("go", "tool", "nm", export).Output()
	if err != nil {
		t.Fatalf("go tool nm: %v", err)
	}
	count := 0
	for line := range strings.Lines(string(nm)) {
		fields := strings.Fields(line)
		if len(fields) >= 3 && (fields[1] == "T" || fields[1] == "t") {
			count++
		}
	}
	t.Logf("functions compiled into %s: %d (budget %d)", pkg, count, budget)
	if count > budget {
		t.Errorf("%s now compiles %d functions, over the budget of %d.\n"+
			"A command package pays for every method of every SDK generic type it can reach "+
			"(op.Result, pagination.Iterator, stream.Stream): see pkg/c8y/op/doc.go in go-c8y and "+
			"its TestCompiledFunctionBudget. Check the go-c8y pin and what the package newly names, "+
			"or raise the budget if the addition is deliberate.", pkg, count, budget)
	}
}

// statModule stats every Go file, go.mod and go.sum of the module. go test
// caches a result as long as the test binary and the files the test process
// opens or stats are unchanged, and it does not see what the go commands run
// by the test read. The test binary depends on neither the command packages
// nor the go-c8y pin, so without this a cached pass would hide a change, also
// in CI, which restores the build cache.
func statModule(t *testing.T) {
	t.Helper()
	gomod, err := exec.Command("go", "env", "GOMOD").Output()
	if err != nil {
		t.Fatalf("go env GOMOD: %v", err)
	}
	root := filepath.Dir(strings.TrimSpace(string(gomod)))
	err = filepath.WalkDir(root, func(path string, d fs.DirEntry, err error) error {
		switch {
		case err != nil:
			return err
		case d.IsDir() && path != root && (strings.HasPrefix(d.Name(), ".") || d.Name() == "node_modules"):
			return filepath.SkipDir
		case d.IsDir():
			return nil
		case strings.HasSuffix(path, ".go"), d.Name() == "go.mod", d.Name() == "go.sum":
			_, err = os.Stat(path)
			return err
		}
		return nil
	})
	if err != nil {
		t.Fatalf("stat the module files: %v", err)
	}
}
