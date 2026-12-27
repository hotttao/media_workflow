// Package assembly produces a silent vertical clip from owner-authorized stills.
// No filenames, network URLs, filter expressions or executable names come from the client.
package assembly

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"media_agent/workflow/biz/shared/catalog"
)

type Shot struct {
	Resource string `json:"resource_id"`
	Caption  string `json:"caption"`
	Seconds  int    `json:"seconds"`
}
type Command struct {
	Name       string `json:"name"`
	Definition string `json:"definition_id"`
	Shots      []Shot `json:"shots"`
}

func (in Command) Valid() bool {
	if len(in.Shots) < 1 || len(in.Shots) > 6 || len(in.Name) > 240 || strings.TrimSpace(in.Name) == "" || strings.ContainsRune(in.Name, 0) || uuid.Validate(in.Definition) != nil {
		return false
	}
	for _, s := range in.Shots {
		if s.Seconds < 1 || s.Seconds > 5 || utf8.RuneCountInString(s.Caption) > 40 || strings.ContainsAny(s.Caption, "\r\n\x00") || uuid.Validate(s.Resource) != nil {
			return false
		}
	}
	return true
}

// Bound simultaneous decodes. The process has no interaction with the caller's terminal.
var capacity = make(chan struct{}, 2)

func Render(ctx context.Context, shots []Shot, images [][]byte) ([]byte, error) {
	select {
	case capacity <- struct{}{}:
		defer func() { <-capacity }()
	default:
		return nil, catalog.Fail("encoder_busy", nil)
	}
	dir, err := os.MkdirTemp("", "workflow-assembly-")
	if err != nil {
		return nil, err
	}
	defer os.RemoveAll(dir)
	args := []string{"-nostdin", "-v", "error", "-filter_complex_threads", "1"}
	filters, concat := []string{}, ""
	font := "/usr/share/fonts/opentype/noto/NotoSansCJK-Bold.ttc"
	for i, shot := range shots {
		file := fmt.Sprintf("input%02d", i)
		if err := os.WriteFile(dir+"/"+file, images[i], 0600); err != nil {
			return nil, err
		}
		args = append(args, "-protocol_whitelist", "file", "-f", "image2", "-threads", "1", "-i", file)
		frames := shot.Seconds * 24
		move := fmt.Sprintf("1+0.09*on/%d", frames)
		if i%2 != 0 {
			move = fmt.Sprintf("1.09-0.09*on/%d", frames)
		}
		// A blurred, full-bleed duplicate fills the vertical frame without cutting off the subject.
		f := fmt.Sprintf("[%d:v]setsar=1,split=2[back%d][still%d];[back%d]scale=540:960:force_original_aspect_ratio=increase,crop=540:960,boxblur=24:2,eq=brightness=-0.20[bg%d];[still%d]scale=490:790:force_original_aspect_ratio=decrease[fg%d];[bg%d][fg%d]overlay=(W-w)/2:(H-h)/2,scale=1080:1920,zoompan=z='%s':x='iw/2-iw/zoom/2':y='ih/2-ih/zoom/2':d=%d:s=540x960:fps=24", i, i, i, i, i, i, i, i, i, move, frames)
		if shot.Caption != "" {
			caption := []rune(shot.Caption)
			lines := []string{}
			for len(caption) > 0 {
				n := min(len(caption), 14)
				lines = append(lines, string(caption[:n]))
				caption = caption[n:]
			}
			if err := os.WriteFile(dir+"/"+file+".txt", []byte(strings.Join(lines, "\n")), 0600); err != nil {
				return nil, err
			}
			f += fmt.Sprintf(",drawtext=fontfile=%s:textfile=%s.txt:expansion=none:fontcolor=white:fontsize=31:line_spacing=9:box=1:boxcolor=black@0.56:boxborderw=13:x=(w-text_w)/2:y=h-120-text_h", font, file)
		}
		filters = append(filters, f+fmt.Sprintf(",format=yuv420p,setsar=1[v%d]", i))
		concat += fmt.Sprintf("[v%d]", i)
	}
	filters = append(filters, concat+fmt.Sprintf("concat=n=%d:v=1:a=0[v]", len(shots)))
	args = append(args, "-filter_complex", strings.Join(filters, ";"), "-map", "[v]", "-an", "-threads", "2", "-c:v", "libx264", "-preset", "veryfast", "-crf", "23", "-maxrate", "900k", "-bufsize", "1200k", "-movflags", "+faststart", "out.mp4")
	ctx, cancel := context.WithTimeout(ctx, 16*time.Second)
	defer cancel()
	cmd := exec.CommandContext(ctx, "ffmpeg", args...)
	cmd.Dir = dir
	if err := cmd.Run(); err != nil {
		return nil, catalog.Fail("encode_failed", nil)
	}
	raw, err := os.ReadFile(dir + "/out.mp4")
	if err != nil {
		return nil, err
	}
	if len(raw) == 0 || len(raw) > 4<<20 {
		return nil, catalog.Fail("clip_too_large", nil)
	}
	return raw, nil
}
