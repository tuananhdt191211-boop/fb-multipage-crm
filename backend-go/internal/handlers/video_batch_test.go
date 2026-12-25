package handlers

// Test "Tạo hàng loạt": trộn đoạn, xếp giờ, dùng lại đoạn đã dựng, mỗi video một Page, xoá giữa chừng, quyền theo khách.

import (
	"encoding/base64"
	"encoding/json"
	"fmt"
	"math/rand"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"fb-multipage-crm/internal/models"
)

func poolOf(clips, each int) []videoPart {
	var out []videoPart
	for c := 0; c < clips; c++ {
		for k := 0; k < each; k++ {
			out = append(out, videoPart{ClipID: uint(c + 1), Start: float64(k * 3), End: float64(k*3 + 3)})
		}
	}
	return out
}

func TestVideoBatchMix(t *testing.T) {
	pool := poolOf(5, 4) // 5 video gốc, 20 đoạn
	pool[0].Role, pool[4].Role, pool[8].Role, pool[19].Role = "open", "open", "open", "end"
	began := time.Now()
	got := mixPool(pool, 200, 15, rand.New(rand.NewSource(1)))
	if len(got) != 200 {
		t.Fatalf("5 video gốc phải đủ cho 200 bản, được %d", len(got))
	}
	if d := time.Since(began); d > 5*time.Second {
		t.Fatalf("trộn quá lâu: %v", d)
	}
	used := map[int]int{}
	for n, a := range got {
		if len(a) != 5 || pool[a[0]].Role != "open" || a[4] != 19 {
			t.Fatalf("bản %d sai cấu trúc: %v", n, a)
		}
		set := map[int]bool{}
		for _, i := range a {
			if set[i] {
				t.Fatalf("bản %d lặp đoạn: %v", n, a)
			}
			set[i] = true
			used[i]++
		}
		for _, b := range got[:n] {
			same := 0
			for _, i := range b {
				if set[i] {
					same++
				}
			}
			if same > 4 {
				t.Fatalf("hai bản trùng hết đoạn: %v %v", a, b)
			}
		}
	}
	if len(used) != 20 {
		t.Fatalf("phải dùng hết kho đoạn, mới dùng %d", len(used))
	}
	// Kho quá nhỏ: trả ít bản thay vì tạo bản trùng
	if n := len(mixPool(poolOf(1, 4), 50, 9, rand.New(rand.NewSource(1)))); n < 2 || n > 4 {
		t.Fatalf("4 đoạn chọn 3 chỉ có tối đa 4 bản khác nhau, được %d", n)
	}
}

func TestVideoBatchSlots(t *testing.T) {
	loc := loadTZ(autoDefaultTZ)
	pages := make([]string, 20)
	for i := range pages {
		pages[i] = fmt.Sprint("p", i)
	}
	start := time.Date(2030, 1, 1, 12, 0, 0, 0, loc)
	got := batchSlots(pages, 200, 10, start, 8, 22, loc)
	day, last := map[string]int{}, map[string]time.Time{}
	for i, s := range got {
		at := s.At.In(loc)
		if at.Before(start) || at.Hour() < 8 || at.Hour() >= 22 || (i > 0 && s.At.Before(got[i-1].At)) {
			t.Fatalf("giờ đăng sai: %v", at)
		}
		k := s.Page + at.Format("0102")
		if day[k]++; day[k] > 10 {
			t.Fatalf("%s quá 10 bài một ngày", k)
		}
		if prev, ok := last[s.Page]; ok && s.At.Sub(prev) < 80*time.Minute {
			t.Fatalf("%s đăng quá sát nhau", s.Page)
		}
		last[s.Page] = s.At
	}
	if len(got) != 200 || len(last) != 20 {
		t.Fatalf("%d bài trên %d Page", len(got), len(last))
	}
}

func TestVideoBatchFlow(t *testing.T) {
	e := newVideoEnv(t)
	a, b := e.clip(), e.clip()
	pool := []videoPart{}
	for _, id := range []uint{a, b} {
		for k := 0; k < 3; k++ {
			pool = append(pool, videoPart{ClipID: id, Start: float64(k) * 0.6, End: float64(k)*0.6 + 0.6})
		}
	}
	body := func(change func(m map[string]any)) map[string]any {
		m := map[string]any{"title": "Áo khoác", "ratio": "9:16", "pool": pool, "seconds": 5, "count": 3, "post_mode": "schedule", "page_ids": []string{"p1", "p2"},
			"per_day": 10, "from_hour": 0, "to_hour": 24, "hooks": []string{"Một", "Hai"}, "captions": []string{"C1", "C2", "C3"},
			"overlays": map[string]string{"0": base64.StdEncoding.EncodeToString(textPNG(t, 720, 1280))}}
		if change != nil {
			change(m)
		}
		return m
	}
	for name, f := range map[string]func(m map[string]any){
		"Page của khách khác": func(m map[string]any) { m["page_ids"] = []string{"other"} },
		"quá trần mỗi Page":   func(m map[string]any) { m["per_day"] = 26 },
		"khung giờ ngược":     func(m map[string]any) { m["from_hour"], m["to_hour"] = 20, 8 },
		"quá 200":             func(m map[string]any) { m["count"] = 201 },
		"chưa có kho":         func(m map[string]any) { m["count"] = 21 },
		"nhạc lạ":             func(m map[string]any) { m["music_ids"] = []uint{a} },
		"chữ sai cỡ": func(m map[string]any) {
			m["overlays"] = map[string]string{"0": base64.StdEncoding.EncodeToString(textPNG(t, 9, 9))}
		},
	} {
		if code, out := e.call("POST", "/batches", "7", body(f)); code != http.StatusBadRequest {
			t.Fatalf("%s: %d %v", name, code, out)
		}
	}
	if code, _ := e.call("POST", "/batches", "8", body(nil)); code != http.StatusBadRequest {
		t.Fatal("không dùng được video của khách khác")
	}

	// seconds = 5 nhưng cả kho chỉ có 3,6 giây: chỉ có một bản khác nhau
	code, out := e.call("POST", "/batches", "7", body(nil))
	if code != http.StatusCreated || out["batch"].(map[string]any)["count"].(float64) != 1 {
		t.Fatalf("kho nhỏ: %d %v", code, out)
	}
	if code, _ := e.call("DELETE", "/batches/1", "7", nil); code != http.StatusOK {
		t.Fatal("xoá loạt")
	}

	// Ghép sẵn ba bản có đoạn dùng chung để xem dựng lại đoạn cũ
	if code, out = e.call("POST", "/batches", "7", body(nil)); code != http.StatusCreated {
		t.Fatalf("tạo: %v", out)
	}
	var first models.VideoProject
	e.db.Where("batch_id = 2").First(&first)
	first.PageIDsJSON = `["p1"]` // giờ chạy test quyết định Page nào tới lượt trước, nên cố định lại
	e.db.Model(&models.VideoProject{}).Where("id = ?", first.ID).Update("page_ids_json", first.PageIDsJSON)
	var spec videoSpec
	_ = json.Unmarshal([]byte(first.SpecJSON), &spec)
	if spec.Clips[0].Text != "Một" || spec.HookKey != "0" || first.Caption != "C1" {
		t.Fatalf("câu mở đầu / chú thích: %+v", spec)
	}
	for i, page := range []string{"p2", "p1"} {
		p := first
		p.ID, p.PageIDsJSON, p.Caption = 0, `["`+page+`"]`, fmt.Sprint("C", i+2)
		s := spec
		s.Clips = append([]videoPart{}, spec.Clips[:3+i]...)
		raw, _ := json.Marshal(s)
		p.SpecJSON = string(raw)
		if err := e.db.Create(&p).Error; err != nil {
			t.Fatal(err)
		}
	}
	past := time.Now().Add(-time.Hour)
	e.db.Exec("UPDATE video_projects SET scheduled_at = ?", past) // máy chủ dựng trễ
	// Video lẻ xếp hàng sau vẫn được dựng trước cả loạt
	if code, _ := e.call("POST", "/projects", "7", map[string]any{"spec": specFor(a)}); code != http.StatusCreated {
		t.Fatal("video lẻ")
	}
	e.v.renderNext()
	var single models.VideoProject
	if e.db.Where("batch_id = 0").First(&single); single.Status != "ready" {
		t.Fatal("video lẻ phải được dựng trước")
	}
	segs := 0
	for i := 0; i < 3; i++ {
		e.v.renderNext()
		files, _ := filepath.Glob(filepath.Join(e.v.batch.dir, "*.mov"))
		if i == 0 {
			segs = len(files)
		} else if len(files) != segs {
			t.Fatalf("đoạn cũ phải được dùng lại: %d -> %d", segs, len(files))
		}
	}
	if segs != len(spec.Clips) {
		t.Fatalf("số đoạn đã dựng: %d", segs)
	}
	var posts []models.ScheduledPost
	e.db.Order("id").Find(&posts)
	if len(posts) != 3 || posts[0].PageIDsJSON != `["p1"]` || posts[1].PageIDsJSON != `["p2"]` || posts[0].MediaURL == posts[1].MediaURL {
		t.Fatalf("mỗi video một Page: %+v", posts)
	}
	if gap := posts[2].ScheduledAt.Sub(posts[0].ScheduledAt); gap < batchLateGap-time.Second {
		t.Fatalf("dựng trễ không được đăng dồn lên cùng Page: %v", gap)
	}
	// Danh sách chính chỉ có video lẻ và số đếm của loạt
	_, out = e.call("GET", "", "7", nil)
	bs := out["batches"].([]any)
	if len(out["projects"].([]any)) != 1 || len(bs) != 1 || bs[0].(map[string]any)["ready"].(float64) != 3 || bs[0].(map[string]any)["scheduled"].(float64) != 3 {
		t.Fatalf("danh sách: %v", out)
	}
	if _, out = e.call("GET", "/batches/2?page=1", "7", nil); out["total"].(float64) != 3 || out["projects"].([]any)[0].(map[string]any)["url"] == "" {
		t.Fatalf("chi tiết loạt: %v", out)
	}
	for _, m := range []string{"GET", "DELETE"} {
		if code, _ := e.call(m, "/batches/2", "8", nil); code != http.StatusNotFound {
			t.Fatal("khách khác không được đụng vào loạt")
		}
	}
	// Dọn tệp cũ: đã đăng quá 3 ngày thì xoá tệp, video mới giữ nguyên
	e.db.Exec("UPDATE scheduled_posts SET status = 'published', updated_at = ? WHERE id = 1", time.Now().AddDate(0, 0, -4))
	e.v.cleanBatches()
	var ps []models.VideoProject
	e.db.Where("batch_id = 2").Order("id").Find(&ps)
	if ps[0].Path != "" || ps[1].Path == "" {
		t.Fatalf("dọn tệp: %q %q", ps[0].Path, ps[1].Path)
	}
	// Xoá: bài đang đăng dở được giữ lại, bài chờ bị gỡ; video bị xoá lúc đang dựng không sinh bài mồ côi
	e.db.Exec("UPDATE scheduled_posts SET status = 'processing' WHERE id = 2")
	if code, _ := e.call("DELETE", "/batches/2", "7", nil); code != http.StatusOK {
		t.Fatal("xoá loạt")
	}
	var left, pending int64
	e.db.Model(&models.VideoProject{}).Where("batch_id = 2").Count(&left)
	e.db.Model(&models.ScheduledPost{}).Where("status = 'pending'").Count(&pending)
	if left != 1 || pending != 0 {
		t.Fatalf("sau khi xoá còn %d video, %d bài chờ", left, pending)
	}
	if _, err := os.Stat(ps[1].Path); err != nil {
		t.Fatal("video đang đăng phải còn tệp")
	}
	gone := ps[2]
	if err := e.v.renderProject(&gone); err != errProjectGone {
		t.Fatalf("video đã xoá: %v", err)
	}
	gone.Path = ps[1].Path
	if err := e.v.schedulePost(&gone); err != errProjectGone {
		t.Fatalf("không được tạo bài mồ côi: %v", err)
	}
	if e.db.Model(&models.ScheduledPost{}).Where("status = 'pending'").Count(&pending); pending != 0 {
		t.Fatal("bài mồ côi")
	}
}

func TestVideoBatchPool(t *testing.T) {
	src := []planSource{{clip: models.VideoClip{ID: 1}, dur: 30}, {clip: models.VideoClip{ID: 2}, dur: 600}}
	var p videoPlan
	fillPool(&p, nil, src) // AI hỏng
	if p.Note == "" || len(p.Clips) < 30 || len(p.Clips) > batchMaxPool {
		t.Fatalf("chia đều: %d đoạn", len(p.Clips))
	}
	clips := []any{}
	for k := 0; k < 14; k++ {
		clips = append(clips, map[string]any{"video": 2.0, "start": float64(k * 10), "end": float64(k*10 + 3), "role": map[bool]string{true: "open", false: "lạ"}[k == 0]})
	}
	p = videoPlan{}
	fillPool(&p, map[string]any{"clips": clips, "hooks": []any{"A", "", 3.0, "B"}, "captions": []any{"C"}}, src)
	if p.Note != "" || len(p.Clips) != 14 || p.Clips[0].Role != "open" || p.Clips[1].Role != "" || len(p.Hooks) != 2 || len(p.Captions) != 1 {
		t.Fatalf("kho AI: %+v", p)
	}
	p = videoPlan{}
	fillPool(&p, map[string]any{"clips": clips[:3]}, src)
	if len(p.Clips) != 24 {
		t.Fatalf("AI chọn quá ít thì bù: %d", len(p.Clips))
	}
}
