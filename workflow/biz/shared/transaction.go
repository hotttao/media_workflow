package shared

import "context"

// TxRunner applies one local transaction to all repositories using the supplied context.
type TxRunner interface {
	RunInTx(ctx context.Context, fn func(ctx context.Context) error) error
}
