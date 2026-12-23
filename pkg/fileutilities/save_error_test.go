package fileutilities

import (
	"errors"
	"path/filepath"
	"strings"
	"testing"
	"testing/iotest"
)

// P32: a failed copy names its cause.
func TestWriteToFileCopyError(t *testing.T) {
	cause := errors.New("the connection was lost")
	_, err := WriteToFile(iotest.ErrReader(cause), filepath.Join(t.TempDir(), "out"), false, false, nil)
	if err == nil || !strings.Contains(err.Error(), cause.Error()) {
		t.Errorf("error %v", err)
	}
}
