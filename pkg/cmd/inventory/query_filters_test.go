package inventory

import (
	"go/ast"
	"go/parser"
	"go/token"
	"path/filepath"
	"sort"
	"strings"
	"testing"
)

// The platform ignores type, fragmentType, owner, childDeviceId and ids when a
// query is sent with them, and the SDK refuses or folds such a combination
// (go-c8y TestLive_InventoryQueryMatrix). agents list, inventory list, inventory
// count, inventory find (and findByText), devices list, and the device group,
// device profile and smart group lists must keep v2.59.0 requests, so none of
// them may set a filter (the child filters ChildAdditionID and ChildAssetID
// included) together with Query or DeviceQuery on the same options: a file
// which sets one of those queries must not set the filters, and the other way
// round. The commands call no devices.Find; if one does, FindOptions is
// checked like ListOptions.
func TestInventoryCommandsNeverCombineFiltersWithQuery(t *testing.T) {
	queryFields := map[string]bool{"Query": true, "DeviceQuery": true}
	filterFields := map[string]bool{"Type": true, "FragmentType": true, "Owner": true, "IDs": true, "ChildDeviceID": true, "ChildAdditionID": true, "ChildAssetID": true}
	optionTypes := map[string]bool{"agents": true, "managedobjects": true, "devices": true, "devicegroups": true, "deviceprofiles": true, "smartgroups": true}
	optionNames := map[string]bool{"ListOptions": true, "FindOptions": true}

	var files []string
	for _, dir := range []string{"../agents", ".", "../devices", "../devicegroups", "../deviceprofiles", "../smartgroups"} {
		m, err := filepath.Glob(filepath.Join(dir, "*.go"))
		if err != nil {
			t.Fatal(err)
		}
		files = append(files, m...)
	}
	checked := 0
	for _, file := range files {
		if strings.HasSuffix(file, "_test.go") {
			continue
		}
		f, err := parser.ParseFile(token.NewFileSet(), file, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		var queries, filters []string
		ast.Inspect(f, func(n ast.Node) bool {
			switch n := n.(type) {
			case *ast.CompositeLit:
				sel, ok := n.Type.(*ast.SelectorExpr)
				if !ok || !optionNames[sel.Sel.Name] {
					return true
				}
				if pkg, ok := sel.X.(*ast.Ident); !ok || !optionTypes[pkg.Name] {
					return true
				}
				checked++
				for _, elt := range n.Elts {
					if kv, ok := elt.(*ast.KeyValueExpr); ok {
						if k, ok := kv.Key.(*ast.Ident); ok {
							classify(k.Name, queryFields, filterFields, &queries, &filters)
						}
					}
				}
			case *ast.AssignStmt:
				for _, lhs := range n.Lhs {
					if sel, ok := lhs.(*ast.SelectorExpr); ok {
						if id, ok := sel.X.(*ast.Ident); ok && id.Name == "opt" {
							classify(sel.Sel.Name, queryFields, filterFields, &queries, &filters)
						}
					}
				}
			}
			return true
		})
		if len(queries) > 0 && len(filters) > 0 {
			sort.Strings(queries)
			sort.Strings(filters)
			t.Errorf("%s sets %v together with %v on list options: the platform ignores the filters next to a query", file, filters, queries)
		}
	}
	if checked < 10 {
		t.Fatalf("only %d ListOptions literals found in %d files: the scan does not see the commands", checked, len(files))
	}
}

func classify(name string, queryFields, filterFields map[string]bool, queries, filters *[]string) {
	switch {
	case queryFields[name]:
		*queries = append(*queries, name)
	case filterFields[name]:
		*filters = append(*filters, name)
	}
}
