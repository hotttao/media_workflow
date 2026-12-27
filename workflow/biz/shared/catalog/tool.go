// Package catalog defines the typed boundary of one independently authorized tool operation.
package catalog

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
)

type Failure struct {
	Code    string `json:"code"`
	Details any    `json:"details,omitempty"`
}

func (f *Failure) Error() string { return f.Code }

// Fail reports a safe business failure. Database and transport errors must stay internal.
func Fail(code string, details any) error { return &Failure{Code: code, Details: details} }

type Tool struct {
	Name, Description string
	Write             bool
	Input             reflect.Type
	Invoke            func(context.Context, string, json.RawMessage) (any, error)
}

func Define[I, O any](name, description string, write bool, fn func(context.Context, string, I) (O, error)) Tool {
	return Tool{Name: name, Description: description, Write: write, Input: reflect.TypeFor[I](),
		Invoke: func(ctx context.Context, owner string, raw json.RawMessage) (any, error) {
			var in I
			decoder := json.NewDecoder(bytes.NewReader(raw))
			decoder.DisallowUnknownFields()
			decoder.UseNumber()
			if !json.Valid(raw) || decoder.Decode(&in) != nil {
				return nil, Fail("invalid_input", nil)
			}
			return fn(ctx, owner, in)
		}}
}
