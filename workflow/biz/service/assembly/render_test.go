package assembly

import (
	"bytes"
	"context"
	"image"
	"image/png"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
)

func TestRender(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not installed")
	}
	var img bytes.Buffer
	if err := png.Encode(&img, image.NewRGBA(image.Rect(0, 0, 72, 96))); err != nil {
		t.Fatal(err)
	}
	video, err := Render(context.Background(), []Shot{{Caption: "开场 50% : 试片", Seconds: 1}, {Seconds: 2}}, [][]byte{img.Bytes(), img.Bytes()})
	if err != nil || !bytes.Contains(video, []byte("ftyp")) {
		t.Fatalf("bad clip %d %v", len(video), err)
	}
	if _, err := exec.LookPath("ffprobe"); err == nil {
		file := filepath.Join(t.TempDir(), "sample.mp4")
		if err = os.WriteFile(file, video, 0600); err != nil {
			t.Fatal(err)
		}
		out, err := exec.Command("ffprobe", "-v", "error", "-show_entries", "stream=width,height,nb_frames", "-of", "csv=p=0", file).Output()
		if err != nil || string(out) != "540,960,72\n" {
			t.Fatalf("frames %q %v", out, err)
		}
	}
}
