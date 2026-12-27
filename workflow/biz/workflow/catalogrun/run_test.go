package catalogrun

import (
	"context"
	"encoding/json"
	"errors"
	"media_agent/workflow/biz/shared/catalog"
	"testing"
)

type fakeStore struct {
	digest string
	result []byte
	write  bool
	fail   error
}

func (f *fakeStore) RunInTx(ctx context.Context, fn func(context.Context) error) error {
	return fn(ctx)
}
func (f *fakeStore) Lock(_ context.Context, _ string, write bool) error {
	f.write = write
	return f.fail
}
func (f *fakeStore) Find(context.Context, string, string, string) (string, []byte, error) {
	return f.digest, f.result, nil
}
func (f *fakeStore) Save(_ context.Context, _, _, _, digest string, result []byte) error {
	f.digest = digest
	f.result = result
	return nil
}

func TestReceiptRetry(t *testing.T) {
	ctx := context.Background()
	store := &fakeStore{}
	r := Runner{Tx: store, Receipts: store}
	calls := 0
	op := catalog.Define("save", "", true, func(_ context.Context, owner string, input map[string]any) (map[string]any, error) {
		calls++
		if owner != "owner" {
			t.Fatal("wrong principal")
		}
		return input, nil
	})
	first := json.RawMessage(`{"a":9007199254740993,"b":2}`)
	if _, err := r.Run(ctx, op, "owner", "", first); err == nil {
		t.Fatal("request key is required")
	}
	store.fail = errors.New("transaction lock failed")
	if _, err := r.Run(ctx, op, "owner", "k", first); !errors.Is(err, store.fail) || calls != 0 {
		t.Fatal("lock failure ignored")
	}
	store.fail = nil
	for _, raw := range []json.RawMessage{first, json.RawMessage(`{"b": 2, "a":9007199254740993}`)} {
		got, err := r.Run(ctx, op, "owner", "k", raw)
		if err != nil || string(got) != string(first) || !store.write || calls != 1 {
			t.Fatal(err, string(got), calls)
		}
	}
	_, err := r.Run(ctx, op, "owner", "k", json.RawMessage(`{"a":9007199254740992,"b":2}`))
	if err == nil || err.Error() != "request_conflict" || calls != 1 {
		t.Fatal("content mismatch reused key", err)
	}
	op.Write = false
	if _, err := r.Run(ctx, op, "owner", "", first); err != nil || store.write || calls != 2 {
		t.Fatal("read used a receipt or incorrect lock")
	}
}
