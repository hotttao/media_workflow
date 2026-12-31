package draft

import (
	"errors"
	"regexp"
	"slices"
	"strings"
)

var ErrUnbound = errors.New("unbound workflow node")
var namePattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9_.-]{0,95}$`)

type Capability struct {
	InteractiveImage bool              `json:"interactive_image,omitempty"`
	AutomaticImage   bool              `json:"automatic_image,omitempty"`
	ImageInputs      *ImageConstraints `json:"image_inputs,omitempty"`
	VideoDefinition  string            `json:"video_definition_id,omitempty"`
	Key              string            `json:"key"`
	Parameter        string            `json:"parameter,omitempty"`
	Binding          string            `json:"binding,omitempty"`
	DefinitionID     string            `json:"definition_id,omitempty"`
	Ports            []string          `json:"ports,omitempty"`
	Output           string            `json:"output,omitempty"`
}

var Builtins = []Capability{
	{Key: "builtin.copy"}, {Key: "builtin.crop", Parameter: "size"}, {Key: "builtin.flip"},
	{Key: "builtin.grayscale"}, {Key: "builtin.rotate", Parameter: "angle"},
}

func (n Node) validSettings() bool {
	if n.DefinitionID != "" && !ValidID(n.DefinitionID) {
		return false
	}
	device, pull := strings.CutPrefix(n.Binding, "pull:")
	if pull && !namePattern.MatchString(device) || !pull && n.Binding != "" && n.Binding != "local" {
		return false
	}
	if n.Capability != "" && !namePattern.MatchString(n.Capability) {
		return false
	}
	builtin := slices.IndexFunc(Builtins, func(c Capability) bool { return c.Key == n.Capability })
	if n.Binding == "local" && n.Capability != "" && builtin < 0 {
		return false
	}
	if n.Params == nil {
		return true
	}
	if size := n.Params.Size; size != nil && (builtin < 0 || Builtins[builtin].Parameter != "size" || *size < 1 || *size > 4096) {
		return false
	}
	if angle := n.Params.Angle; angle != nil && (builtin < 0 || Builtins[builtin].Parameter != "angle" || (*angle != 90 && *angle != 180 && *angle != 270)) {
		return false
	}
	return true
}

// Order returns a stable execution order. Every image operand has at most
// one producer. Nodes without a link read the Job image, leaves are outputs.
func (d Draft) Order(publish bool) ([]Node, error) {
	if publish && len(d.Nodes) == 0 {
		return nil, ErrUnbound
	}
	nodes := make(map[string]Node, len(d.Nodes))
	for _, n := range d.Nodes {
		if len(n.Links) > 32 || !n.validSettings() {
			return nil, ErrInvalid
		}
		if publish && (n.Capability == "" || n.Binding == "" || n.DefinitionID == "") {
			return nil, ErrUnbound
		}
		nodes[n.Key] = n
	}
	var ready []string
	var rootType string
	children := make(map[string][]string)
	remaining := make(map[string]int)
	for _, n := range d.Nodes {
		if len(n.Links) == 0 {
			// All roots consume the single input image of this job.
			if publish && rootType != "" && !strings.EqualFold(rootType, n.DefinitionID) {
				return nil, ErrInvalid
			}
			rootType = n.DefinitionID
			ready = append(ready, n.Key)
			continue
		}
		ports := map[string]bool{}
		for _, ref := range n.Inputs {
			ports[ref.Port] = true
		}
		for _, link := range n.Links {
			parent, ok := nodes[link.Source]
			if !ok || ports[link.Port] || !validKey(link.Port) || link.Output != "image" ||
				(!strings.HasPrefix(n.Binding, "pull:") && link.Port != "image") ||
				(parent.DefinitionID != "" && n.DefinitionID != "" && !strings.EqualFold(parent.DefinitionID, n.DefinitionID)) {
				return nil, ErrInvalid
			}
			ports[link.Port] = true
			children[link.Source] = append(children[link.Source], n.Key)
			remaining[n.Key]++
		}
	}
	ordered := make([]Node, 0, len(d.Nodes))
	for len(ready) > 0 {
		slices.Sort(ready)
		key := ready[0]
		ordered = append(ordered, nodes[key])
		ready = ready[1:]
		for _, child := range children[key] {
			remaining[child]--
			if remaining[child] == 0 {
				ready = append(ready, child)
			}
		}
	}
	if len(ordered) != len(d.Nodes) {
		return nil, ErrInvalid
	}
	return ordered, nil
}
