package cmdutil

import "context"

type withoutCacheKey struct{}

// WithoutCache returns a context whose requests are neither answered from the
// response cache nor stored in it. Use it to read an object which is changed and
// sent back as a whole.
func WithoutCache(ctx context.Context) context.Context {
	return context.WithValue(ctx, withoutCacheKey{}, true)
}

func isWithoutCache(ctx context.Context) bool {
	without, _ := ctx.Value(withoutCacheKey{}).(bool)
	return without
}
