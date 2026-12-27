package draft

import (
	"errors"
	"strings"
	"testing"
)

func TestGraphValidation(t *testing.T) {
	valid := Input{Port: "brief", DefinitionID: "039841c6-e274-49e6-ad09-7abb349e96e6", Path: []int32{}}
	compose := Node{Key: "compose", Inputs: []Input{valid}}
	for _, nodes := range [][]Node{{}, {compose, {Key: "preview", Inputs: []Input{valid}}}} {
		if err := (Draft{Name: strings.Repeat("文", 150), Nodes: nodes}).Validate(); err != nil {
			t.Fatal(err)
		}
	}
	for name, nodes := range map[string][]Node{
		"missing graph":      nil,
		"missing inputs":     {{Key: "compose"}},
		"duplicate node":     {compose, compose},
		"duplicate port":     {{Key: "compose", Inputs: []Input{valid, valid}}},
		"reserved node":      {{Key: "input", Inputs: []Input{}}},
		"ambiguous key":      {{Key: "node.output", Inputs: []Input{}}},
		"missing path":       {{Key: "compose", Inputs: []Input{{Port: "brief", DefinitionID: valid.DefinitionID}}}},
		"invalid definition": {{Key: "compose", Inputs: []Input{{Port: "brief", DefinitionID: "invalid", Path: []int32{1}}}}},
		"overlong key":       {{Key: strings.Repeat("文", 129), Inputs: []Input{}}},
	} {
		t.Run(name, func(t *testing.T) {
			if err := (Draft{Name: "example", Nodes: nodes}).Validate(); !errors.Is(err, ErrInvalid) {
				t.Fatalf("expected invalid draft, got %v", err)
			}
		})
	}
}
