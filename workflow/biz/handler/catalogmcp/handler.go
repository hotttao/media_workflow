// Package catalogmcp binds authorized tools to the existing stateless MCP transport.
package catalogmcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"net/http"

	"github.com/google/jsonschema-go/jsonschema"
	"media_agent/internal/hertz_infra/mcpprotocol"
	"media_agent/workflow/biz/shared/catalog"
)

type Executor interface {
	Run(context.Context, catalog.Tool, string, string, json.RawMessage) (json.RawMessage, error)
}

type operation struct {
	tool        catalog.Tool
	schema      *mcpprotocol.Validator
	description map[string]any
}

func build(t catalog.Tool) (operation, error) {
	input, err := jsonschema.ForType(t.Input, nil)
	if err != nil {
		return operation{}, err
	}
	required := []string{"input"}
	fields := map[string]any{"input": input}
	if t.Write {
		required = append(required, "request_key")
		fields["request_key"] = map[string]any{"type": "string", "minLength": 1, "maxLength": 128, "description": "Stable per-item key. Reuse only for an identical retry."}
	}
	item := map[string]any{"type": "object", "properties": fields, "required": required, "additionalProperties": false}
	shape := map[string]any{"type": "object", "properties": map[string]any{"items": map[string]any{"type": "array", "minItems": 1, "maxItems": 16, "items": item}}, "required": []string{"items"}, "additionalProperties": false}
	checker, err := mcpprotocol.CompileSchema(item)
	if err != nil {
		return operation{}, err
	}
	desc := map[string]any{"name": t.Name, "description": t.Description + " Process 1-16 items in order. Each item returns data or a code. Successful writes commit independently.", "inputSchema": shape, "annotations": map[string]any{"readOnlyHint": !t.Write}}
	return operation{tool: t, schema: checker, description: desc}, nil
}

func New(name string, access Access, executor Executor, tools []catalog.Tool) (http.Handler, error) {
	ops := make([]operation, 0, len(tools))
	seen := map[string]bool{}
	for _, t := range tools {
		if seen[t.Name] || t.Name == "" {
			return nil, errors.New("invalid or duplicate tool name")
		}
		op, err := build(t)
		if err != nil {
			return nil, fmt.Errorf("schema for %s: %w", t.Name, err)
		}
		ops = append(ops, op)
		seen[t.Name] = true
	}
	h := mcpprotocol.NewNamedHandler(name, true, func(ctx context.Context, header http.Header) (mcpprotocol.Caller, int, error) {
		p, ok := access.caller(ctx, header, "POST", "/mcp")
		if !ok {
			return nil, http.StatusUnauthorized, errAuth
		}
		c := &caller{principal: p, executor: executor}
		for _, op := range ops {
			if !p.permits(op.tool.Name, op.tool.Write) {
				continue
			}
			c.ops = append(c.ops, op)
		}
		return c, 0, nil
	})
	return mcpprotocol.WithOrigins(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if access.infra != nil && (r.Method != "POST" || r.URL.RequestURI() != "/mcp") {
			http.Error(w, "invalid MCP target", http.StatusForbidden)
			return
		}
		h.ServeHTTP(w, r)
	}), nil), nil
}

type caller struct {
	principal
	executor Executor
	ops      []operation
}

func (c *caller) Call(ctx context.Context, method string, raw []byte) ([]byte, bool, error) {
	switch method {
	case "tools/list":
		c.audit(ctx, method)
		list := make([]any, 0, len(c.ops))
		for _, op := range c.ops {
			list = append(list, op.description)
		}
		result, err := json.Marshal(map[string]any{"tools": list})
		return result, true, err
	case "tools/call":
		var req struct {
			Name      string                     `json:"name"`
			Arguments map[string]json.RawMessage `json:"arguments"`
		}
		var items []json.RawMessage
		if json.Unmarshal(raw, &req) == nil && len(req.Arguments) == 1 && json.Unmarshal(req.Arguments["items"], &items) == nil && len(items) > 0 && len(items) <= 16 {
			for _, op := range c.ops {
				if op.tool.Name == req.Name {
					out, err := c.process(ctx, op, items)
					return out, true, err
				}
			}
		}
		return nil, true, &mcpprotocol.RPCError{Code: -32602, Message: "Unknown tool or invalid arguments. Supply 1-16 items."}
	default:
		return nil, false, nil
	}
}

func (c *caller) process(ctx context.Context, op operation, items []json.RawMessage) ([]byte, error) {
	c.audit(ctx, op.tool.Name)
	if op.tool.Name == "create_workflow_draft" && len(items) > 1 {
		// Preflight before executing any item. Other malformed items still
		// get individual errors and cannot hide duplicates elsewhere.
		keys := make(map[string]bool, len(items))
		for _, raw := range items {
			var key struct {
				Value string `json:"request_key"`
			}
			if json.Unmarshal(raw, &key) != nil || key.Value == "" {
				continue
			}
			if keys[key.Value] {
				return nil, &mcpprotocol.RPCError{Code: -32602, Message: "Duplicate request_key. Supply a different key for each draft."}
			}
			keys[key.Value] = true
		}
	}
	rows := make([]any, 0, len(items))
	failed := false
	for _, raw := range items {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		var item struct {
			Key   string          `json:"request_key"`
			Input json.RawMessage `json:"input"`
		}
		if op.schema.Validate(raw) != nil || json.Unmarshal(raw, &item) != nil {
			rows = append(rows, catalog.Failure{Code: "invalid_input"})
			failed = true
			continue
		}
		// A single video can be 32 MiB before base64 and the MCP text
		// representation. Keep batches of metadata cheap and bound media reads.
		if op.tool.Name == "get_resource" && len(items) > 1 {
			var read struct {
				Content bool `json:"include_content"`
			}
			if json.Unmarshal(item.Input, &read) != nil || read.Content {
				rows = append(rows, catalog.Failure{Code: "invalid_input"})
				failed = true
				continue
			}
		}
		data, err := c.executor.Run(catalog.WithQueue(ctx, c.queue), op.tool, c.owner, item.Key, item.Input)
		if err != nil {
			failed = true
			var failure *catalog.Failure
			if !errors.As(err, &failure) {
				// Never log the supplied descriptor, query parameters, or driver message.
				slog.ErrorContext(ctx, "catalog operation failed", "tool", op.tool.Name, "cause_type", fmt.Sprintf("%T", err))
				failure = &catalog.Failure{Code: "internal_error"}
			}
			rows = append(rows, failure)
			continue
		}
		rows = append(rows, map[string]any{"data": data})
	}
	result := map[string]any{"results": rows}
	text, err := json.Marshal(result)
	if err != nil {
		return nil, err
	}
	return json.Marshal(map[string]any{"structuredContent": result, "isError": failed, "content": []map[string]string{{"type": "text", "text": string(text)}}})
}
