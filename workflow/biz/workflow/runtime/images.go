package runtime

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	_ "image/gif"
	"image/jpeg"
	"image/png"

	d "media_agent/workflow/biz/domain/runtime"
)

const maxImage = 1 << 20

func readImage(raw []byte) (image.Image, string, error) {
	if len(raw) > maxImage {
		return nil, "", d.TooLarge
	}
	cfg, format, err := image.DecodeConfig(bytes.NewReader(raw))
	if err != nil || cfg.Height < 1 || cfg.Width < 1 || format != "png" && format != "jpeg" && format != "gif" {
		return nil, "", d.BadImage
	}
	if int64(cfg.Width)*int64(cfg.Height) > 12_000_000 {
		return nil, "", d.TooLarge
	}
	img, kind, err := image.Decode(bytes.NewReader(raw))
	if err != nil || kind != format || img.Bounds().Dx() > cfg.Width || img.Bounds().Dy() > cfg.Height {
		return nil, "", d.BadImage
	}
	return img, kind, nil
}

// Raster operations are deterministic and never invoke a provider or a shell.
func transform(n d.Node, raw []byte) ([]byte, error) {
	if n.Capability == "builtin.copy" {
		return raw, nil
	}
	src, kind, err := readImage(raw)
	if err != nil {
		return nil, err
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	width, height := w, h
	angle := n.Params.Angle
	switch n.Capability {
	case "builtin.crop":
		width, height = max(1, w/2), max(1, h/2)
		if n.Params.Size > 0 {
			width, height = min(w, n.Params.Size), min(h, n.Params.Size)
		}
	case "builtin.rotate":
		if angle == 0 {
			angle = 90
		}
		if angle == 90 || angle == 270 {
			width, height = h, w
		} else if angle != 180 {
			return nil, d.Invalid
		}
	case "builtin.flip", "builtin.grayscale":
	default:
		return nil, d.Invalid
	}
	dst := image.NewNRGBA(image.Rect(0, 0, width, height))
	if n.Capability == "builtin.crop" {
		draw.Draw(dst, dst.Bounds(), src, b.Min.Add(image.Pt((w-width)/2, (h-height)/2)), draw.Src)
	} else {
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				dx, dy := x, y
				p := color.NRGBAModel.Convert(src.At(x+b.Min.X, y+b.Min.Y)).(color.NRGBA)
				switch n.Capability {
				case "builtin.flip":
					dx = w - 1 - x
				case "builtin.grayscale":
					lum, _, _ := color.RGBToYCbCr(p.R, p.G, p.B)
					p.R, p.G, p.B = lum, lum, lum
				case "builtin.rotate":
					switch angle {
					case 90:
						dx, dy = h-1-y, x
					case 180:
						dx, dy = w-1-x, h-1-y
					case 270:
						dx, dy = y, w-1-x
					}
				}
				dst.SetNRGBA(dx, dy, p)
			}
		}
	}
	var out bytes.Buffer
	if kind == "jpeg" {
		for _, quality := range []int{92, 80, 65, 50} {
			out.Reset()
			err = jpeg.Encode(&out, dst, &jpeg.Options{Quality: quality})
			if err != nil || out.Len() <= maxImage {
				break
			}
		}
	} else {
		err = png.Encode(&out, dst)
	}
	if err != nil {
		return nil, d.BadImage
	}
	if out.Len() > maxImage {
		return nil, d.TooLarge
	}
	return out.Bytes(), nil
}
