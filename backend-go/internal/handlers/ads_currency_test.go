package handlers

import (
	"context"
	"math"
	"strings"
	"testing"
	"time"

	"fb-multipage-crm/internal/models"
)

func TestAdsCurrency(t *testing.T) {
	e := newAdsMgrEnv(t)
	rateCache.Lock()
	rateCache.rates = map[string]float64{"VND": 1, "USD": 1.0 / 25000, "EUR": 1.0 / 30000}
	rateCache.updated, rateCache.fetched = time.Now(), time.Now()
	rateCache.Unlock()
	aID, tok := e.register("Chủ shop", "a@ads.vn")
	_, other := e.register("Khách B", "b@ads.vn")
	e.connect(tok, "meta", "EAAtoken", "900")
	e.anyRange = true
	const path = "/api/v1/ads/currency"

	for _, bad := range []map[string]any{{"currency": "usd"}, {"currency": "USD", "custom": map[string]any{"VND": 0}}, {"currency": "USD", "custom": map[string]any{"VND": -1}}, {"currency": "USD", "custom": map[string]any{"x": 1}}} {
		if code, _ := e.call(tok, "PUT", path, bad); code != 400 {
			t.Fatalf("%v phải bị từ chối: %d", bad, code)
		}
	}
	spend := func() (models.AdAlert, adsAnalysis) {
		set := e.h.alertOf(int64(aID))
		return set, e.h.analyze(context.Background(), int64(aID), set)
	}
	if _, r := spend(); r.Totals["VND"].Spend != 380000 {
		t.Fatalf("mặc định không quy đổi: %+v", r.Totals)
	}
	if code, out := e.call(tok, "PUT", path, map[string]any{"currency": "USD"}); code != 200 || out["currency"] != "USD" {
		t.Fatalf("lưu: %d %v", code, out)
	}
	_, r := spend()
	if got := r.Totals["USD"]; math.Abs(got.Spend-15.2) > 1e-9 || got.Messages != 8 || len(r.Totals) != 1 || !strings.Contains(alertText(r), "15,20 USD") {
		t.Fatalf("tỉ giá tự động: %+v", r.Totals)
	}
	e.call(tok, "PUT", path, map[string]any{"currency": "USD", "custom": map[string]any{"VND": 0.0001}})
	if _, r = spend(); math.Abs(r.Totals["USD"].Spend-38) > 1e-9 {
		t.Fatalf("tỉ giá tự nhập: %+v", r.Totals)
	}
	// số liệu gốc trong bộ đệm không bị sửa
	e.call(tok, "PUT", path, map[string]any{"currency": ""})
	if _, r = spend(); r.Totals["VND"].Spend != 380000 || r.Items[0].Currency != "VND" {
		t.Fatalf("bộ đệm bị sửa: %+v", r.Totals)
	}
	if _, out := e.call(other, "GET", path, nil); out["currency"] != "" {
		t.Fatalf("cài đặt của khách khác: %v", out)
	}
	// tiền không có tỉ giá: giữ nguyên, không ra 0
	e.call(tok, "PUT", path, map[string]any{"currency": "XYZ"})
	if _, r = spend(); r.Totals["VND"].Spend != 380000 {
		t.Fatalf("thiếu tỉ giá: %+v", r.Totals)
	}
	// mục tiêu nhập bằng VND vẫn đúng khi xem bằng USD
	conv := newAdsConverter(models.AdAlert{DisplayCurrency: "USD"})
	if s := conv.targets(models.AdAlert{TargetCurrency: "VND", TargetMessageCost: 50000}); s.TargetCurrency != "USD" || math.Abs(s.TargetMessageCost-2) > 1e-9 {
		t.Fatalf("mục tiêu: %+v", s)
	}
	if v := adsCross(rateCache.rates, "EUR", "USD"); math.Abs(v-1.2) > 1e-9 {
		t.Fatalf("tỉ giá chéo: %v", v)
	}
}
