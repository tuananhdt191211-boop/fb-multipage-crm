package agents

import (
	"strings"
	"testing"
	"time"
)

func TestDecodeDraft(t *testing.T) {
	good := `{"description":"Áo khoác","seo_title":"Áo khoác","seo_description":"Xem áo khoác","posts":["Khám phá áo khoác"],"faq":[{"question":"Mua ở đâu?","answer":"Xem trang sản phẩm"}],"video_script":"Cảnh giới thiệu"}`
	if _, err := DecodeDraft(good); err != nil { t.Fatal(err) }
	for _, bad := range []string{good+"{}", strings.Replace(good, `"posts":["Khám phá áo khoác"]`, `"posts":[]`,1), strings.Replace(good, `"posts":`, `"extra":1,"posts":`,1), strings.Repeat("x", 50000)} {
		if _, err := DecodeDraft(bad); err == nil { t.Fatal("accepted invalid draft") }
	}
}
func TestSchedule(t *testing.T) {
	now := time.Date(2026,12,30,10,0,0,0,time.UTC)
	out, err := Schedule(now,now.Add(time.Hour),120,3)
	if err != nil || len(out)!=3 || out[2].Sub(out[0])!=4*time.Hour { t.Fatal(out,err) }
	if _,err=Schedule(now,now,120,3); err==nil { t.Fatal("accepted past schedule") }
	if _,err=Schedule(now,now.Add(time.Hour),1,3); err==nil { t.Fatal("accepted short gap") }
	if _,err=Schedule(now,now.Add(30*24*time.Hour),120,3); err==nil { t.Fatal("accepted beyond window") }
}
