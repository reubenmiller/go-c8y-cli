package c8ystream

import "testing"

// P10: a response is checked once, not again for every document of a list
// (--outputFileRaw asks for the pages with each document).
func TestCapturedPageIsValidatedOnce(t *testing.T) {
	body := []byte(`{"managedObjects":[{"id":"1"}]}`)
	capture := &templateCapture{}
	capture.add(templatePage{method: "GET", path: "/inventory/managedObjects", body: body}, nil, nil)

	// a second look at the body would not find JSON anymore
	body[0] = 'x'
	if pages, _, _ := capture.get(); len(pages) != 1 {
		t.Errorf("pages = %d, want 1", len(pages))
	}
}
