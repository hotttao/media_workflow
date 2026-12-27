package catalog

import "context"

type queueKey struct{}

func WithQueue(ctx context.Context, binding string) context.Context {
	if binding == "" {
		return ctx
	}
	return context.WithValue(ctx, queueKey{}, binding)
}
func Queue(ctx context.Context) string {
	q, _ := ctx.Value(queueKey{}).(string)
	return q
}
