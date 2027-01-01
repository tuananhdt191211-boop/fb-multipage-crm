package handlers

// Tạo video — phần dựng bằng ffmpeg (xem docs/video-studio.md).
// Từng đoạn được dựng riêng thành một tệp cùng kích thước / tốc độ khung hình, rồi nối lại không nén lần hai và trộn nhạc.
// Làm tuần tự như vậy để ít tốn bộ nhớ: máy chủ nhỏ chỉ có khoảng 512MB RAM.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	stdlog "log"
	"math"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
)

const (
	renderFPS        = 30
	renderSampleRate = 44100
	// Chỉ nhận các định dạng chứa thật; chặn danh sách phát (m3u8, concat...) vì chúng có thể trỏ tới tệp / địa chỉ khác
	mediaFormats = "mov,matroska,webm,mp3,wav,aac,ogg,flac"
)

type mediaInfo struct {
	Duration      float64
	Width, Height int
	HasVideo      bool
	HasAudio      bool
}

func safeInput(path string) []string {
	return []string{"-protocol_whitelist", "file", "-format_whitelist", mediaFormats, "-i", path}
}

func probeMedia(ctx context.Context, path string) (mediaInfo, error) {
	var info mediaInfo
	args := append([]string{"-v", "error", "-show_entries", "format=duration:stream=codec_type,width,height,duration:stream_disposition=attached_pic:stream_side_data=rotation", "-of", "json"}, safeInput(path)...)
	out, err := exec.CommandContext(ctx, "ffprobe", args...).Output()
	if err != nil {
		return info, errors.New("không đọc được tệp video / âm thanh")
	}
	var p struct {
		Format  struct{ Duration string }
		Streams []struct {
			CodecType   string `json:"codec_type"`
			Width       int
			Height      int
			Duration    string
			Disposition struct {
				AttachedPic int `json:"attached_pic"`
			}
			SideDataList []struct{ Rotation float64 } `json:"side_data_list"`
		}
	}
	if err := json.Unmarshal(out, &p); err != nil {
		return info, errors.New("không đọc được thông tin video")
	}
	info.Duration, _ = strconv.ParseFloat(p.Format.Duration, 64)
	for _, s := range p.Streams {
		switch {
		case s.CodecType == "audio":
			info.HasAudio = true
		case s.CodecType == "video" && s.Disposition.AttachedPic == 0 && !info.HasVideo:
			info.HasVideo, info.Width, info.Height = true, s.Width, s.Height
			for _, d := range s.SideDataList {
				if r := math.Abs(d.Rotation); r == 90 || r == 270 { // video điện thoại quay dọc
					info.Width, info.Height = s.Height, s.Width
				}
			}
			if info.Duration <= 0 {
				info.Duration, _ = strconv.ParseFloat(s.Duration, 64)
			}
		}
	}
	return info, nil
}

func runFFmpeg(ctx context.Context, args ...string) (string, error) {
	cmd := exec.CommandContext(ctx, "ffmpeg", append([]string{"-hide_banner", "-nostdin", "-y", "-nostats"}, args...)...)
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	err := cmd.Run()
	log := stderr.String()
	if err == nil {
		return log, nil
	}
	if ctx.Err() != nil {
		return log, errors.New("dựng video quá lâu nên đã dừng, hãy thử video ngắn hơn")
	}
	lines := strings.Split(strings.TrimSpace(log), "\n")
	// Dòng cuối thường chỉ là hệ quả; nguyên nhân thật nằm ở vài dòng trước nên ghi cả vào nhật ký máy chủ
	stdlog.Printf("[video] ffmpeg lỗi (%v): %s", err, strings.Join(lines[max(0, len(lines)-8):], " | "))
	return log, errors.New("ffmpeg: " + cutRunes(lines[len(lines)-1], 250))
}

// ---------------------------------------------------------------- Bỏ khoảng lặng

type span struct{ from, to int } // tính theo khung hình của đoạn đã đổi tốc độ, nửa mở [from, to)

var silenceRe = regexp.MustCompile(`silence_(start|end): (-?[0-9.]+)`)

// speechSpans đổi nhật ký silencedetect thành các khoảng GIỮ LẠI (chừa pad giây mỗi bên để không cụt tiếng)
func speechSpans(log string, dur, speed float64) []span {
	const pad = 0.15
	total := int(math.Round(dur / speed * renderFPS))
	whole := []span{{0, total}}
	var out []span
	cur := 0.0
	add := func(a, b float64) {
		f, t := int(math.Round(a/speed*renderFPS)), int(math.Round(b/speed*renderFPS))
		if t > total {
			t = total
		}
		if n := len(out); n > 0 && f <= out[n-1].to {
			f = out[n-1].to
		}
		if t-f >= 5 {
			out = append(out, span{f, t})
		}
	}
	open := false
	for _, m := range silenceRe.FindAllStringSubmatch(log, -1) {
		v, _ := strconv.ParseFloat(m[2], 64)
		if m[1] == "start" {
			if v > 0 {
				add(cur, math.Min(v+pad, dur))
			}
			open = true
		} else {
			cur = math.Max(0, v-pad)
			open = false
		}
	}
	if !open {
		add(cur, dur)
	}
	kept := 0
	for _, s := range out {
		kept += s.to - s.from
	}
	// Gần như im lặng hết (video chỉ có hình) hoặc quá vụn: giữ nguyên đoạn
	if kept < renderFPS || len(out) > 80 {
		return whole
	}
	return out
}

// ---------------------------------------------------------------- Dựng

type renderClip struct {
	Still      bool   // internal JPEG created by the product agent
	Speech     string // optional scene audio for Still
	Path       string
	Start, End float64
	Speed      float64
	Mute       bool
	HasAudio   bool
	Overlay    string // PNG trong suốt đúng kích thước khung hình, rỗng = không có chữ
}

type renderJob struct {
	Clips           []renderClip
	W, H            int
	Blur            bool // true: giữ trọn khung hình trên nền mờ; false: phóng to cắt đầy khung
	Fade            bool
	CutSilence      bool
	Enhance         bool
	Loudness        bool
	Narration       string
	NarrationVolume float64
	Music           string
	MusicVolume     float64 // 0..1
	Dir, Out        string
	Cache           string // tạo hàng loạt: thư mục giữ các đoạn đã dựng để dùng lại
	Progress        func(int)
}

func even(n int) int { return n / 2 * 2 }

func (j *renderJob) segment(ctx context.Context, i int, out string) (frames int, err error) {
	c := j.Clips[i]
	dur := c.End - c.Start
	seek := []string{"-ss", fmt.Sprintf("%.3f", c.Start), "-t", fmt.Sprintf("%.3f", dur)}
	audio := c.HasAudio && !c.Mute
	total := int(math.Round(dur / c.Speed * renderFPS))
	keep := []span{{0, total}}
	if j.CutSilence && audio {
		log, err := runFFmpeg(ctx, append(append(append([]string{}, seek...), safeInput(c.Path)...), "-vn", "-af", "silencedetect=noise=-35dB:d=0.6", "-f", "null", "-")...)
		if err != nil {
			return 0, err
		}
		keep = speechSpans(log, dur, c.Speed)
	}
	var sel []string
	for _, s := range keep {
		frames += s.to - s.from
		// lệch nửa khung hình để số thập phân không làm thừa / thiếu khung
		sel = append(sel, fmt.Sprintf("between(t,%.4f,%.4f)", (float64(s.from)-0.5)/renderFPS, (float64(s.to)-0.5)/renderFPS))
	}
	if frames < 1 {
		return 0, errors.New("đoạn video quá ngắn")
	}
	cut := len(keep) > 1 || keep[0].from > 0 || keep[0].to < total
	outDur := float64(frames) / renderFPS

	args := append([]string{"-v", "error", "-threads", "2"}, append(seek, safeInput(c.Path)...)...)
	next := 1
	audioIndex := 0
	if c.Still {
		args = []string{"-v", "error", "-threads", "1", "-loop", "1", "-framerate", strconv.Itoa(renderFPS), "-t", fmt.Sprintf("%.3f", dur), "-i", c.Path}
		if audio {
			args = append(args, safeInput(c.Speech)...)
			audioIndex = next

			next++
		}
	}
	overlayIn, silentIn := -1, -1
	if c.Overlay != "" {
		args = append(args, "-i", c.Overlay)
		overlayIn = next
		next++
	}
	if !audio {
		args = append(args, "-f", "lavfi", "-i", fmt.Sprintf("anullsrc=r=%d:cl=stereo", renderSampleRate))
		silentIn = next
	}

	var f strings.Builder
	fmt.Fprintf(&f, "[0:v:0]setpts=PTS/%.4f,fps=%d:start_time=0,tpad=stop_mode=clone:stop_duration=1", c.Speed, renderFPS)
	if cut {
		fmt.Fprintf(&f, ",select='%s',setpts=N/%d/TB", strings.Join(sel, "+"), renderFPS)
	}
	f.WriteString(",scale=w='trunc(iw*sar/2)*2':h=ih,setsar=1")
	if j.Blur {
		bw, bh := even(j.W/8), even(j.H/8)
		fmt.Fprintf(&f, ",split[s1][s2];[s1]scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,boxblur=5:2,scale=%d:%d,setsar=1[bg];[s2]scale=%d:%d:force_original_aspect_ratio=decrease:force_divisible_by=2,setsar=1[fg];[bg][fg]overlay=(W-w)/2:(H-h)/2",
			bw, bh, bw, bh, j.W, j.H, j.W, j.H)
	} else {
		fmt.Fprintf(&f, ",scale=%d:%d:force_original_aspect_ratio=increase,crop=%d:%d,setsar=1", j.W, j.H, j.W, j.H)
	}
	if j.Enhance {
		f.WriteString(",eq=contrast=1.06:saturation=1.15:brightness=0.01,unsharp=5:5:0.4")
	}
	if overlayIn > 0 {
		fmt.Fprintf(&f, "[v0];[v0][%d:v]overlay=0:0", overlayIn)
	}
	fd := math.Min(0.3, outDur/4)
	in, outFade := j.Fade && i > 0, j.Fade && i < len(j.Clips)-1
	if in {
		fmt.Fprintf(&f, ",fade=t=in:st=0:d=%.3f", fd)
	}
	if outFade {
		fmt.Fprintf(&f, ",fade=t=out:st=%.3f:d=%.3f", outDur-fd, fd)
	}
	f.WriteString(",format=yuv420p[v];")

	if audio {
		fmt.Fprintf(&f, "[%d:a:0]aresample=%d:async=1:first_pts=0,aformat=sample_fmts=fltp:channel_layouts=stereo,atempo=%.4f,apad=whole_dur=%.3f", audioIndex, renderSampleRate, c.Speed, dur/c.Speed+1)
		if c.Still {
			f.WriteString(",adelay=400:all=1")
		}
		if cut {
			// mỗi khối âm thanh dài đúng một khung hình nên cắt xong tiếng vẫn khớp hình
			fmt.Fprintf(&f, ",asetnsamples=n=%d,aselect='%s',asetpts=N/SR/TB", renderSampleRate/renderFPS, strings.Join(sel, "+"))
		}
	} else {
		fmt.Fprintf(&f, "[%d:a]anull", silentIn)
	}
	if in {
		fmt.Fprintf(&f, ",afade=t=in:st=0:d=%.3f", fd)
	}
	if outFade {
		fmt.Fprintf(&f, ",afade=t=out:st=%.3f:d=%.3f", outDur-fd, fd)
	}
	f.WriteString("[a]")

	args = append(args, "-filter_complex", f.String())
	args = append(args, "-map", "[v]", "-map", "[a]", "-frames:v", strconv.Itoa(frames), "-t", fmt.Sprintf("%.4f", outDur),
		"-c:v", "libx264", "-preset", "veryfast", "-crf", "21", "-x264-params", "rc-lookahead=10", "-threads", "2", "-r", strconv.Itoa(renderFPS), "-video_track_timescale", "30000",
		"-c:a", "pcm_s16le", "-ar", strconv.Itoa(renderSampleRate), "-map_metadata", "-1", out)
	_, err = runFFmpeg(ctx, args...)
	return frames, err
}

// render dựng xong ghi vào j.Out và trả thời lượng (giây)
func (j *renderJob) render(ctx context.Context) (float64, error) {
	var list strings.Builder
	total, anyAudio := 0, false
	for i, c := range j.Clips {
		name, n, err := j.cachedSegment(ctx, i)
		if err != nil {
			return 0, fmt.Errorf("đoạn %d: %w", i+1, err)
		}
		total += n
		anyAudio = anyAudio || (c.HasAudio && !c.Mute)
		fmt.Fprintf(&list, "file '%s'\n", name)
		if j.Progress != nil {
			j.Progress((i + 1) * 90 / len(j.Clips))
		}
	}
	listPath := filepath.Join(j.Dir, "list.txt")
	if err := os.WriteFile(listPath, []byte(list.String()), 0o644); err != nil {
		return 0, err
	}
	dur := float64(total) / renderFPS
	args := []string{"-v", "error", "-f", "concat", "-safe", "0", "-i", listPath}
	voice := "[0:a]"
	if j.Loudness && anyAudio && dur >= 3 { // loudnorm cần ít nhất 3 giây; đoạn ngắn hơn mà im lặng làm nó trả ra số hỏng
		voice += "loudnorm=I=-16:TP=-1.5:LRA=11,"
	}
	// Ghi rõ stereo: ffmpeg 5.1 (bản có sẵn trên Render) không tự chọn được kiểu kênh sau loudnorm và dừng với lỗi
	// "Error while processing the decoded data for stream #0:1"
	voice += fmt.Sprintf("aresample=%d,aformat=channel_layouts=stereo,apad=whole_dur=%.3f", renderSampleRate, dur+1) // đệm thêm, -t cắt lại: 5.1 trả thiếu vài chục mili giây cuối
	filter := voice + "[a]"
	if j.Music != "" {
		args = append(args, "-stream_loop", "-1")
		args = append(args, safeInput(j.Music)...)
		fd := math.Min(1.5, dur/3)
		filter = fmt.Sprintf("%s[v];[1:a:0]aresample=%d,aformat=channel_layouts=stereo,volume=%.3f,afade=t=out:st=%.3f:d=%.3f[m];[v][m]amix=inputs=2:duration=first:normalize=0,alimiter=limit=0.95:level=0[a]",
			voice, renderSampleRate, j.MusicVolume, dur-fd, fd)
	}
	if j.Narration != "" {
		idx := 1
		if j.Music != "" {
			idx = 2
		}
		args = append(args, safeInput(j.Narration)...)
		filter = strings.TrimSuffix(filter, "[a]") + fmt.Sprintf("[bed];[%d:a:0]aresample=%d,aformat=channel_layouts=stereo,volume=%.3f[n];[bed][n]amix=inputs=2:duration=first:normalize=0,alimiter=limit=0.95:level=0[a]", idx, renderSampleRate, j.NarrationVolume)
	}
	args = append(args, "-filter_complex", filter, "-map", "0:v", "-map", "[a]", "-c:v", "copy", "-c:a", "aac", "-b:a", "128k",
		"-t", fmt.Sprintf("%.4f", dur), "-movflags", "+faststart", "-f", "mp4", j.Out)
	_, err := runFFmpeg(ctx, args...)
	return dur, err
}
