package handlers

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"os/exec"
	"testing"
	"time"
)

func TestAgentCreativeVideo(t *testing.T) {
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skip("ffmpeg not available")
	}
	if _, err := exec.LookPath("ffprobe"); err != nil {
		t.Skip("ffprobe not available")
	}
	makePhoto := func(c color.Color) image.Image {
		img := image.NewRGBA(image.Rect(0, 0, 640, 480))
		draw.Draw(img, img.Bounds(), &image.Uniform{C: c}, image.Point{}, draw.Src)
		return img
	}
	a, b := makePhoto(color.RGBA{R: 170, G: 30, B: 50, A: 255}), makePhoto(color.RGBA{R: 10, G: 170, B: 90, A: 255})
	var raw bytes.Buffer
	if err := png.Encode(&raw, a); err != nil {
		t.Fatal(err)
	}
	decoded, err := decodeCreativePhoto(raw.Bytes())
	if err != nil {
		t.Fatal(err)
	}
	if creativeFrame(decoded, 1080, 1080).Bounds().Dx() != 1080 {
		t.Fatal("invalid poster size")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()
	path, err := renderCreativeVideo(ctx, []image.Image{a, b}, t.TempDir())
	if err != nil {
		t.Fatal(err)
	}
	info, err := probeMedia(ctx, path)
	if err != nil {
		t.Fatal(err)
	}
	if !info.HasVideo || info.HasAudio || info.Width != 720 || info.Height != 1280 || info.Duration < 5.8 || info.Duration > 6.3 {
		t.Fatalf("unexpected output: %+v", info)
	}
	if _, err := decodeCreativePhoto([]byte("<svg/>")); err == nil {
		t.Fatal("accepted non-raster input")
	}
}

func TestAgentCreativeMediaSelection(t *testing.T) {
	v := agentCreative{ImageURL: "https://cdn.example.test/agent/photo.jpg", VideoURL: "https://cdn.example.test/agent/video.mp4"}
	for _, kind := range []string{"none", "image", "video"} {
		if _, ok := v.media(kind); !ok {
			t.Fatal(kind)
		}
	}
	for _, kind := range []string{"https://arbitrary.example.test", "audio", ""} {
		if _, ok := v.media(kind); ok {
			t.Fatal("accepted unsafe media", kind)
		}
	}
	v.VideoURL = "https://localhost/test.mp4"
	if _, ok := v.media("video"); ok {
		t.Fatal("accepted local media")
	}
}
