// Package catalogrun coordinates one authorized operation and its durable receipt.
package catalogrun

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strings"

	"media_agent/workflow/biz/shared/catalog"
)

type Transactions interface {
	RunInTx(context.Context, func(context.Context) error) error
}
type Receipts interface {
	Lock(context.Context, string, bool) error
	Find(ctx context.Context, owner, tool, key string) (digest string, result []byte, err error)
	Save(ctx context.Context, owner, tool, key, digest string, result []byte) error
}
type Runner struct {
	Tx       Transactions
	Receipts Receipts
}

func (r Runner) Run(ctx context.Context, t catalog.Tool, owner, key string, input json.RawMessage) (json.RawMessage, error) {
	if owner == "" || (t.Write && (strings.TrimSpace(key) == "" || len(key) > 128 || strings.ContainsRune(key, 0))) || (!t.Write && key != "") {
		return nil, catalog.Fail("invalid_input", nil)
	}
	receiptName := t.Name
	if binding := catalog.Queue(ctx); binding != "" {
		receiptName += "/" + binding
	}
	var digest string
	if t.Write {
		var in any
		decoder := json.NewDecoder(bytes.NewReader(input))
		decoder.UseNumber()
		if !json.Valid(input) || decoder.Decode(&in) != nil {
			return nil, catalog.Fail("invalid_input", nil)
		}
		raw, err := json.Marshal(in)
		if err != nil {
			return nil, err
		}
		sum := sha256.Sum256(raw)
		digest = hex.EncodeToString(sum[:])
	}
	var result json.RawMessage
	err := r.Tx.RunInTx(ctx, func(ctx context.Context) error {
		// Serialize edits against the same authoritative graph and descriptor set.
		// Inspection releases its shared lock before a person makes a decision.
		if err := r.Receipts.Lock(ctx, owner, t.Write); err != nil {
			return err
		}
		if t.Write {
			old, saved, err := r.Receipts.Find(ctx, owner, receiptName, key)
			if err != nil {
				return err
			}
			if old != "" {
				if old != digest {
					return catalog.Fail("request_conflict", nil)
				}
				result = saved
				return nil
			}
		}
		value, err := t.Invoke(ctx, owner, input)
		if err != nil {
			return err
		}
		result, err = json.Marshal(value)
		if err != nil {
			return err
		}
		if t.Write {
			return r.Receipts.Save(ctx, owner, receiptName, key, digest, result)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return result, nil
}
