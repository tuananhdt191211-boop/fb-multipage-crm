package handlers

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/jpeg"
	"math"
	"os"
	"path/filepath"
	"strings"
	"time"
	"unicode"

	"fb-multipage-crm/internal/models"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"golang.org/x/text/unicode/norm"
)

//go:embed studioassets/DejaVuSans-Bold-Latin.ttf
var studioFont []byte

var studioNames = map[string]string{"vi": "Vietnamese", "en": "English", "fr": "French", "es": "Spanish", "de": "German", "pt": "Portuguese", "id": "Indonesian"}

type studioScenePlan struct {
	voice    string
	language string
	narrate  bool
	lines    []string
}

func studioList(raw string) []string {
	if raw == "" {
		return []string{}
	}
	return strings.Split(raw, ",")
}
func studioValid(langs []string, narrate, generative bool) bool {
	if len(langs) == 0 {
		return !narrate
	}
	if generative || len(langs) > len(studioNames) {
		return false
	}
	seen := map[string]bool{}
	for _, lang := range langs {
		if studioNames[lang] == "" || seen[lang] {
			return false
		}
		seen[lang] = true
	}
	return true
}

func studioPrompt(system, lang string) string {
	return strings.Replace(system, "tiếng Việt", "bằng "+studioNames[lang], 1) +
		"\nWrite all values, including posts, in " + studioNames[lang] + ". Preserve product names. video_script must be a single string with exactly three short spoken sentences separated by the literal | character (intro | factual detail | invitation). Each sentence must be at most 60 characters, Latin script, no numbering, stage directions, URLs, emoji or markup."
}
func studioLines(script string) []string {
	lines := strings.Split(norm.NFC.String(script), "|")
	if len(lines) != 3 {
		return nil
	}
	for i, s := range lines {
		s = strings.Join(strings.Fields(s), " ")
		if len([]rune(s)) > 72 || !strings.ContainsFunc(s, unicode.IsLetter) || strings.ContainsAny(s, "<>@/\\") || strings.Contains(strings.ToLower(s), "www.") {
			return nil
		}
		lines[i] = s
	}
	return lines
}

// Paint subtitles into the source frame so every destination receives the same text.
func studioFrame(photo image.Image, text string, scene int, path string) error {
	f, err := opentype.Parse(studioFont)
	if err != nil {
		return err
	}
	dst := image.NewRGBA(image.Rect(0, 0, 720, 1280))
	fill := func(rect image.Rectangle, c color.Color) {
		draw.Draw(dst, rect, image.NewUniform(c), image.Point{}, draw.Src)
	}
	fill(dst.Bounds(), color.RGBA{15, 23, 42, 255})
	draw.Draw(dst, image.Rect(0, 0, 720, 826), creativeFrame(photo, 720, 826), image.Point{}, draw.Src)
	for i := 0; i < 3; i++ {
		bar := color.RGBA{51, 65, 85, 255}
		if i <= scene {
			bar = color.RGBA{52, 211, 153, 255}
		}
		fill(image.Rect(62+i*190, 855, 238+i*190, 862), bar)
	}
	for size := 38; size >= 22; size -= 2 {
		face, e := opentype.NewFace(f, &opentype.FaceOptions{Size: float64(size), DPI: 72})
		if e != nil {
			return e
		}
		for _, r := range text {
			if _, ok := face.GlyphAdvance(r); !ok {
				face.Close()
				return errors.New("studio_script_failed")
			}
		}
		rows := businessLines(text, face, 560, 4)
		fits := len(rows) <= 3 && strings.Join(rows, " ") == text
		for _, row := range rows {
			fits = fits && font.MeasureString(face, row).Ceil() <= 560
		}
		if fits {
			d := font.Drawer{Dst: dst, Src: image.White, Face: face}
			for i, row := range rows {
				d.Dot = fixed.P(62, 925+i*48)
				d.DrawString(row)
			}
			face.Close()
			out, e := os.Create(path)
			if e != nil {
				return e
			}
			e = jpeg.Encode(out, dst, &jpeg.Options{Quality: 94})
			if closeErr := out.Close(); e == nil {
				e = closeErr
			}
			return e
		}
		face.Close()
	}
	return errors.New("studio_script_failed")
}

func (h *AgentHandler) renderAgentStudio(ctx context.Context, job models.AgentCampaign, photos []image.Image, dir string, s *studioScenePlan) (string, error) {
	j := renderJob{W: 720, H: 1280, Dir: dir, Out: filepath.Join(dir, "studio.mp4"), Fade: true, Loudness: s.narrate}
	if len(photos) == 0 || len(s.lines) != 3 {
		return "", errors.New("studio_render_failed")
	}
	for i, line := range s.lines {
		clip := renderClip{Path: filepath.Join(dir, fmt.Sprintf("frame%d.jpg", i)), Still: true, Speed: 1, End: math.Max(3.5, float64(len([]rune(line)))/14)}
		if err := studioFrame(photos[i%len(photos)], line, i, clip.Path); err != nil {
			return "", err
		}
		j.Clips = append(j.Clips, clip)
	}
	if s.narrate {
		for i, line := range s.lines {
			if ctx.Err() != nil || !voiceReady(h, job.WorkspaceID, s.voice) || h.paused(job) {
				return "", errors.New("studio_voice_failed")
			}
			timeout := 30 * time.Second
			if isMacVoice(s.voice) {
				timeout = 50 * time.Second
			}
			speechCtx, cancel := context.WithTimeout(ctx, timeout)
			data, err := selectedSpeech(speechCtx, h.AI, job.WorkspaceID, line, s.language, s.voice)
			cancel()
			c := &j.Clips[i]
			c.Speech = filepath.Join(dir, fmt.Sprintf("voice%d.mp3", i))
			if err != nil || os.WriteFile(c.Speech, data, 0600) != nil {
				return "", errors.New("studio_voice_failed")
			}
			info, err := probeMedia(ctx, c.Speech)
			if err != nil || !info.HasAudio || info.HasVideo || !(info.Duration >= 0.25 && info.Duration <= 12) {
				return "", errors.New("studio_voice_failed")
			}
			c.HasAudio = true
			c.End = math.Max(c.End, info.Duration+0.9)
		}
	}
	if h.paused(job) {
		return "", errors.New("studio_render_failed")
	}
	dur, err := j.render(ctx)
	if err != nil {
		return "", errors.New("studio_render_failed")
	}
	info, err := probeMedia(ctx, j.Out)
	if err != nil || !info.HasAudio || !info.HasVideo || info.Width != 720 || info.Height != 1280 || math.Abs(info.Duration-dur) > 0.25 {
		return "", errors.New("studio_render_failed")
	}
	return j.Out, nil
}
