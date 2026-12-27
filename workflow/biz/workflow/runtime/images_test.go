package runtime

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"testing"

	"github.com/stretchr/testify/require"
	d "media_agent/workflow/biz/domain/runtime"
)

func source(t *testing.T) []byte {
	t.Helper()
	img := image.NewNRGBA(image.Rect(0, 0, 8, 4))
	for y := 0; y < 4; y++ {
		for x := 0; x < 8; x++ {
			img.SetNRGBA(x, y, color.NRGBA{R: byte(x + 8*y), G: 20, B: 80, A: 200})
		}
	}
	var buf bytes.Buffer
	require.NoError(t, png.Encode(&buf, img))
	return buf.Bytes()
}
func TestTransforms(t *testing.T) {
	raw := source(t)
	for _, tc := range []struct {
		op            string
		p             d.Params
		width, height int
		first         uint8
	}{
		{"crop", d.Params{}, 4, 2, 10},
		{"crop", d.Params{Size: 2}, 2, 2, 11},
		{"rotate", d.Params{}, 4, 8, 24},
		{"rotate", d.Params{Angle: 180}, 8, 4, 31},
		{"rotate", d.Params{Angle: 270}, 4, 8, 7},
		{"flip", d.Params{}, 8, 4, 7},
		{"copy", d.Params{}, 8, 4, 0},
		{"grayscale", d.Params{}, 8, 4, 21},
	} {
		out, err := transform(d.Node{Capability: "builtin." + tc.op, Params: tc.p}, raw)
		require.NoError(t, err)
		img, _, err := readImage(out)
		require.NoError(t, err)
		require.Equal(t, image.Rect(0, 0, tc.width, tc.height), img.Bounds())
		pixel := color.NRGBAModel.Convert(img.At(0, 0)).(color.NRGBA)
		require.Equal(t, tc.first, pixel.R, tc.op)
		require.Equal(t, uint8(200), pixel.A)
		if tc.op == "grayscale" {
			require.Equal(t, pixel.R, pixel.G)
			require.Equal(t, pixel.R, pixel.B)
		}
	}
	_, _, err := readImage(raw[:len(raw)/2])
	require.ErrorIs(t, err, d.BadImage)
	_, _, err = readImage(make([]byte, maxImage+1))
	require.ErrorIs(t, err, d.TooLarge)
}
