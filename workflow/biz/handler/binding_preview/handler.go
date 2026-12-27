// Package binding_preview exposes a stateless MCP tool for caller-supplied samples.
// There is deliberately no access to stored resources, credentials or Job execution.
package binding_preview

import (
	"context"
	_ "embed"
	"encoding/json"
	"net/http"

	"google.golang.org/protobuf/encoding/protojson"

	"media_agent/internal/hertz_infra/mcpprotocol"
	"media_agent/workflow/biz/policy/binding"
)

const tool = "preview_workflow_bindings"

//go:embed input.json
var inputSchema json.RawMessage

type caller struct{ rules *mcpprotocol.Validator }

func New() (http.Handler, error) {
	rules, err := mcpprotocol.CompileSchema(inputSchema)
	if err != nil {
		return nil, err
	}
	endpoint := mcpprotocol.NewNamedHandler("media-workflow", true, func(context.Context, http.Header) (mcpprotocol.Caller, int, error) {
		return caller{rules}, 0, nil
	})
	return mcpprotocol.WithOrigins(endpoint, nil), nil
}

type sample struct {
	ID     string          `json:"id"`
	Source string          `json:"source"`
	Target string          `json:"target"`
	Value  json.RawMessage `json:"value"`
	Fields []binding.Field `json:"fields"`
}
type result struct {
	ID    string          `json:"id"`
	Value json.RawMessage `json:"value,omitempty"`
	Code  string          `json:"error,omitempty"`
}

func project(s *binding.Schema, item sample) result {
	r := result{ID: item.ID}
	src, err := s.Message(item.Source)
	if err != nil {
		r.Code = "unknown_source"
		return r
	}
	if err := (protojson.UnmarshalOptions{RecursionLimit: 8}).Unmarshal(item.Value, src); err != nil {
		r.Code = "invalid_source"
		return r
	}
	dst, err := s.Project(src, item.Target, item.Fields)
	if err != nil {
		r.Code = err.Error()
		return r
	}
	value, err := (protojson.MarshalOptions{UseProtoNames: true}).Marshal(dst)
	if err != nil {
		r.Code = "invalid_target"
		return r
	}
	if len(value) > 64<<10 {
		r.Code = "output_too_large"
		return r
	}
	r.Value = value
	return r
}

func (c caller) Call(ctx context.Context, method string, raw []byte) ([]byte, bool, error) {
	if method == "tools/list" {
		out, err := json.Marshal(map[string]any{"tools": []any{map[string]any{
			"name": tool, "description": "Preview 1–8 independent field projections. Supply a base64 FileDescriptorSet and flat proto3 optional scalar samples. Returns ordered values or per-item errors. No storage, provider calls or Job creation.",
			"annotations": map[string]bool{"readOnlyHint": true}, "inputSchema": inputSchema,
		}}})
		return out, true, err
	}
	if method != "tools/call" {
		return nil, false, nil
	}
	invalid := &mcpprotocol.RPCError{Code: -32602, Message: "Invalid preview arguments"}
	var req struct {
		Name      string
		Arguments json.RawMessage
	}
	var args struct {
		Descriptor []byte   `json:"descriptor_set"`
		Items      []sample `json:"items"`
	}
	if len(raw) > 256<<10 || json.Unmarshal(raw, &req) != nil || req.Name != tool ||
		c.rules.Validate(req.Arguments) != nil || json.Unmarshal(req.Arguments, &args) != nil {
		return nil, true, invalid
	}
	seen := map[string]bool{}
	for _, item := range args.Items {
		if seen[item.ID] || len(item.Value) > 16<<10 {
			return nil, true, invalid
		}
		seen[item.ID] = true
	}
	s, err := binding.Parse(args.Descriptor)
	if err != nil {
		return nil, true, &mcpprotocol.RPCError{Code: -32602, Message: "Unsupported descriptor set"}
	}
	rows := make([]result, 0, len(args.Items))
	failed := false
	for _, item := range args.Items {
		if err := ctx.Err(); err != nil {
			return nil, true, err
		}
		row := project(s, item)
		failed = failed || row.Code != ""
		rows = append(rows, row)
	}
	data := map[string]any{"results": rows}
	content, err := json.Marshal(data)
	if err != nil {
		return nil, true, err
	}
	out, err := json.Marshal(map[string]any{"structuredContent": data, "isError": failed, "content": []any{map[string]string{"type": "text", "text": string(content)}}})
	return out, true, err
}
