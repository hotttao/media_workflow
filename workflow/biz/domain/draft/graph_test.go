package draft

import (
	"testing"

	"github.com/stretchr/testify/require"
)

func TestOrderUsesDependenciesAndChecksPortContracts(t *testing.T) {
	step := func(key string, parents ...string) Node {
		n := Node{Key: key, Inputs: []Input{}, DefinitionID: "afa3be71-1337-45e7-8589-77b28513239a", Capability: "builtin.copy", Binding: "local"}
		for _, parent := range parents {
			n.Links = append(n.Links, Link{Source: parent, Port: "image", Output: "image"})
		}
		return n
	}
	other := step("other")
	other.DefinitionID = "cea3be71-1337-45e7-8589-77b28513239a"
	mixed := Draft{Name: "roots", Nodes: []Node{step("first"), other}}
	require.NoError(t, mixed.Validate())
	_, mixedErr := mixed.Order(true)
	require.ErrorIs(t, mixedErr, ErrInvalid)
	join := step("assemble", "gray", "flip")
	join.Binding = "pull:editor"
	join.Capability = "join"
	join.Links[1].Port = "overlay"
	d := Draft{Name: "movie", Nodes: []Node{join, step("gray", "start"), step("start"), step("flip", "start")}}
	require.NoError(t, d.Validate())
	ordered, err := d.Order(true)
	require.NoError(t, err)
	require.Equal(t, []string{"start", "flip", "gray", "assemble"}, []string{ordered[0].Key, ordered[1].Key, ordered[2].Key, ordered[3].Key})
	for _, bad := range [][]Node{{step("a", "b"), step("b", "a")}, {step("orphan", "missing")}, {step("a"), step("b", "a", "a")}} {
		require.ErrorIs(t, (Draft{Name: "bad", Nodes: bad}).Validate(), ErrInvalid)
	}
	d.Nodes[0].Links[1].Output = "unknown"
	require.ErrorIs(t, d.Validate(), ErrInvalid)
	d.Nodes[0].Links[1].Output = "image"
	d.Nodes[0].Links[1].Port = "image"
	require.ErrorIs(t, d.Validate(), ErrInvalid)
	d.Nodes = d.Nodes[1:]
	d.Nodes[0].Binding = ""
	require.NoError(t, d.Validate())
	_, err = d.Order(true)
	require.ErrorIs(t, err, ErrUnbound)
	size := 0
	d.Nodes[0].Capability = "builtin.crop"
	d.Nodes[0].Params = &Params{Size: &size}
	require.ErrorIs(t, d.Validate(), ErrInvalid)
	size = 300
	require.NoError(t, d.Validate())
}

func TestImageCapabilityCannotBecomeCanvasNode(t *testing.T) {
	for _, automatic := range []bool{false, true} {
		c := Capability{Key: "example.image", DefinitionID: "afa3be71-1337-45e7-8589-77b28513239a", Binding: "pull:desk", Ports: []string{"images"}, InteractiveImage: !automatic, AutomaticImage: automatic}
		require.NoError(t, c.Validate())
		require.Equal(t, &ImageConstraints{MaxImages: 4, PromptRequired: true, MaxPromptChars: 7500}, c.Describe().ImageInputs)
		conflict := c
		conflict.InteractiveImage, conflict.AutomaticImage = true, true
		require.ErrorIs(t, conflict.Validate(), ErrInvalid)
		n := Node{Capability: c.Key, DefinitionID: c.DefinitionID, Binding: c.Binding, Links: []Link{{Port: "images", Source: "a", Output: "image"}}}
		require.False(t, c.Accepts(n))
		c.VideoDefinition = "cea3be71-1337-45e7-8589-77b28513239a"
		require.ErrorIs(t, c.Validate(), ErrInvalid)
		c.VideoDefinition = ""
		c.Ports = []string{"image"}
		require.ErrorIs(t, c.Validate(), ErrInvalid)
		c.InteractiveImage, c.AutomaticImage = false, false
		require.NoError(t, c.Validate())
	}
}
