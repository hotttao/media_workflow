// Package video validates an uploaded video without following external media references.
package video

import (
	"bytes"
	"context"
	"encoding/json"
	"os"
	"os/exec"
	"strconv"
	"time"

	d "media_agent/workflow/biz/domain/runtime"
)

func Probe(ctx context.Context, data []byte) (int, int, error) {
	if len(data) < 32 || len(data) > 32<<20 || string(data[4:8]) != "ftyp" {
		return 0, 0, d.Invalid
	}
	f, err := os.CreateTemp("", "catalog-video-*.mp4")
	if err != nil {
		return 0, 0, err
	}
	defer os.Remove(f.Name())
	_, err = f.Write(data)
	closeErr := f.Close()
	if err != nil {
		return 0, 0, err
	}
	if closeErr != nil {
		return 0, 0, closeErr
	}
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffprobe", "-v", "error", "-protocol_whitelist", "file", "-f", "mov", "-enable_drefs", "0", "-select_streams", "V:0", "-threads", "2", "-count_frames", "-show_entries", "stream=width,height,duration,nb_frames,nb_read_frames", "-of", "json", f.Name())
	cmd.Env = []string{"LC_ALL=C"}
	// Some demuxers report a valid header and exit zero even for a
	// truncated file. Also require a clean decode of all declared frames.
	var diagnostics bytes.Buffer
	cmd.Stderr = &diagnostics
	raw, err := cmd.Output()
	if err != nil {
		if ctx.Err() != nil {
			return 0, 0, ctx.Err()
		}
		if _, ok := err.(*exec.ExitError); ok {
			return 0, 0, d.Invalid
		}
		return 0, 0, err
	}
	if diagnostics.Len() != 0 {
		return 0, 0, d.Invalid
	}
	var info struct {
		Streams []struct {
			Width, Height int
			Duration      string
			Frames        string `json:"nb_frames"`
			Decoded       string `json:"nb_read_frames"`
		}
	}
	if json.Unmarshal(raw, &info) != nil || len(info.Streams) != 1 {
		return 0, 0, d.Invalid
	}
	v := info.Streams[0]
	length, _ := strconv.ParseFloat(v.Duration, 64)
	frames, _ := strconv.Atoi(v.Frames)
	if v.Width <= 0 || v.Height <= 0 || v.Width > 8192 || v.Height > 8192 || !(length > 0 && length <= 600) || frames < 2 || v.Decoded != v.Frames {
		return 0, 0, d.Invalid
	}
	return v.Width, v.Height, nil
}
