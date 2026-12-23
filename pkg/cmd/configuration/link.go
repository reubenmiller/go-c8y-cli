package configuration

import (
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmderrors"
	"github.com/reubenmiller/go-c8y-cli/v2/pkg/cmdutil"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsondoc"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/jsonmodels"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/op"
	"github.com/reubenmiller/go-c8y/v2/pkg/c8y/output"
)

// linkResult returns the result of a write which uploads a file. When the link
// of the binary failed, the configuration was written: as in v2.60.0 it is
// printed, and the command then fails with the error of the link.
func linkResult(res op.Result[jsonmodels.Configuration], link *cmdutil.LinkRecorder) any {
	err := link.Err()
	if err == nil || res.Data.ID() == "" {
		return res
	}
	doc := jsondoc.New(res.Data.Bytes())
	return output.Seq(func(yield func(jsondoc.JSONDoc, error) bool) {
		if yield(doc, nil) {
			yield(jsondoc.Empty(), cmderrors.NewUserError(err.Error()))
		}
	})
}
