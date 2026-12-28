package c8ystream

import (
	"context"
	"errors"
	"io"
	"net/http"
	"slices"
	"testing"
)

// The confirmation of a membership names the user and the group.
func TestUserGroupConfirmation(t *testing.T) {
	var got []string
	groups := []UserGroup{{ID: "2", Given: "2"}, {ID: "3", Given: "three"}}
	for _, call := range EachOf(groups, func(g UserGroup) string { return "user=jdoe, group=" + g.String() }, func(ctx context.Context, g UserGroup) any {
		req, err := http.NewRequestWithContext(ctx, http.MethodPost, "http://localhost/user/t1/groups/"+g.ID+"/users", nil)
		if err != nil {
			t.Fatal(err)
		}
		got = append(got, (&submission{}).confirmMessage("Add user to group", req))
		return nil
	}) {
		call(context.Background())
	}
	if want := []string{"Add user to group [user=jdoe, group=2]", "Add user to group [user=jdoe, group=three (3)]"}; !slices.Equal(got, want) {
		t.Errorf("got %q, want %q", got, want)
	}
}

// A command without input runs once, or once for each call of RunEach.
func TestOnce(t *testing.T) {
	r := &Runner{}
	jobs := 0
	next := r.once(func() (Job, error) {
		jobs++
		r.repeated = nil
		if jobs == 1 {
			r.repeated = &Resolver{} // the item has a second call
		}
		return nil, nil
	})
	for i, want := range []error{nil, nil, io.EOF, io.EOF} {
		if _, err := next(); !errors.Is(err, want) {
			t.Errorf("job %d: %v, want %v", i+1, err, want)
		}
	}
	if jobs != 2 {
		t.Errorf("%d jobs, want 2", jobs)
	}
}
