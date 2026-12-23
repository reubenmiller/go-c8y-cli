package mcpserver

import (
	"context"
	"errors"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func TestDescribeRequester(t *testing.T) {
	wd, _ := os.Getwd()

	r := DescribeRequester(WithRequest(context.Background(), Request{Tool: ToolRead, Command: "  devices list --name \"sensor*\"  "}))
	if r.Folder != wd || r.Project() != filepath.Base(wd) {
		t.Errorf("folder should be the working directory: %+v", r)
	}
	if r.Trigger != "A call of the "+ToolRead+" tool" || r.Command != `devices list --name "sensor*"` {
		t.Errorf("unexpected trigger: %+v", r)
	}

	r = DescribeRequester(WithRequest(context.Background(), Request{Prompt: PromptSwitchSession, Command: "ignored"}))
	if r.Trigger != "The /"+PromptSwitchSession+" prompt" || r.Command != "" {
		t.Errorf("unexpected prompt trigger: %+v", r)
	}
	if c := r.WithoutTrigger(); c.Trigger != "" || c.Folder != wd || r.Trigger == "" {
		t.Errorf("WithoutTrigger should only clear the trigger of a copy: %+v %+v", c, r)
	}

	long := strings.Repeat("x", maxRequesterCommand+50)
	r = DescribeRequester(WithRequest(context.Background(), Request{Tool: ToolWrite, Command: long}))
	if len(r.Command) > maxRequesterCommand+3 {
		t.Errorf("long commands should be truncated: %d", len(r.Command))
	}

	var none *Requester
	if !none.Empty() || none.Project() != "" || none.WithoutTrigger() != nil {
		t.Error("a nil requester should be empty")
	}
}

func TestWebPickerShowsRequester(t *testing.T) {
	notified := make(chan string, 1)
	link, results := startPicker(t, &WebPicker{
		Notify: func(m string) { notified <- m },
		Requester: &Requester{
			Client:  "claude-code 2.1.0",
			Folder:  "/work/project-a",
			Trigger: "A call of the c8y_read tool",
			Command: "devices list --name <b>",
		},
	})

	b := newBrowser(t)
	status, body := b.open(link)
	if status != http.StatusOK {
		t.Fatalf("expected the session list, got %d: %s", status, body)
	}
	for _, want := range []string{
		"<title>project-a: Select a Cumulocity session - Cumulocity</title>",
		"Requested by",
		"claude-code 2.1.0",
		"/work/project-a",
		"A call of the c8y_read tool",
		"devices list --name &lt;b&gt;",
	} {
		if !strings.Contains(body, want) {
			t.Errorf("page should contain %q: %s", want, body)
		}
	}
	if m := <-notified; !strings.Contains(m, "project-a") {
		t.Errorf("notification should name the project: %s", m)
	}

	b.post("/cancel", url.Values{"csrf": {b.csrf}}, nil)
	if r := waitPicker(t, results); !errors.Is(r.err, ErrPickerCancelled) {
		t.Errorf("expected cancel, got %v", r.err)
	}
}

func TestWebPickerWithoutRequester(t *testing.T) {
	link, results := startPicker(t, &WebPicker{})
	b := newBrowser(t)
	_, body := b.open(link)
	if strings.Contains(body, "Requested by") || !strings.Contains(body, "<title>Select a Cumulocity session - Cumulocity</title>") {
		t.Errorf("no requester should be shown: %s", body)
	}
	b.post("/cancel", url.Values{"csrf": {b.csrf}}, nil)
	waitPicker(t, results)
}
