package handlers

import (
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/middleware"
	"fb-multipage-crm/internal/models"
)

// fakeChatAI giả lập AI dịch: nhận {t0: "...", ...} và trả {t0: {lang, text}}; ghi lại các lô đã nhận.
type fakeChatAI struct {
	mu       sync.Mutex
	batches  []map[string]string
	targets  []string
	dropOnce string // bỏ sót khóa này ở lần gọi đầu (mô phỏng AI trả thiếu)
	bad      bool
}

func (f *fakeChatAI) handler(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(r.Body)
	f.mu.Lock()
	defer f.mu.Unlock()
	var req struct {
		Messages []struct{ Content string } `json:"messages"`
	}
	_ = json.Unmarshal(body, &req)
	user := req.Messages[len(req.Messages)-1].Content
	target := strings.TrimSpace(strings.TrimPrefix(strings.SplitN(user, "\n", 2)[0], "Target language:"))
	var batch map[string]string
	if i := strings.Index(user, "Messages (JSON):\n"); i >= 0 {
		_ = json.Unmarshal([]byte(user[i+len("Messages (JSON):\n"):]), &batch)
	}
	f.batches = append(f.batches, batch)
	f.targets = append(f.targets, target)
	out := map[string]any{}
	for k, text := range batch {
		if k == f.dropOnce && len(f.batches) == 1 {
			continue
		}
		lang := "en"
		if strings.ContainsAny(strings.ToLower(text), "àáảãạăắằẳẵặâấầẩẫậèéẻẽẹêếềểễệìíỉĩịòóỏõọôốồổỗộơớờởỡợùúủũụưứừửữựỳýỷỹỵđ") {
			lang = "vi"
		}
		out[k] = map[string]string{"lang": lang, "text": "[" + target + "] " + text}
	}
	reply, _ := json.Marshal(out)
	content := string(reply)
	if f.bad {
		content = "xin lỗi tôi không dịch được"
	}
	w.Header().Set("Content-Type", "application/json")
	_ = json.NewEncoder(w).Encode(map[string]any{"choices": []map[string]any{{"message": map[string]string{"content": content}}}})
}

func (f *fakeChatAI) calls() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.batches)
}

func newTranslateCRMEnv(t *testing.T, f *fakeChatAI) (*tenEnv, *InboxHandler) {
	e := newTenEnv(t)
	migrateInboxCRM(e.db)
	e.db.Exec("TRUNCATE inbox_tags, conversation_tags, inbox_settings, chat_translations RESTART IDENTITY")
	inboxSettingsCache.Lock()
	inboxSettingsCache.m = map[int64]cachedInboxSettings{}
	inboxSettingsCache.Unlock()
	srv := httptest.NewServer(http.HandlerFunc(f.handler))
	t.Cleanup(srv.Close)
	t.Setenv("AI_BASE_URL", srv.URL)
	t.Setenv("AI_API_KEY", "test")
	t.Setenv("AI_MODEL", "fake")
	h := &InboxHandler{DB: e.db, Cfg: e.cfg, HTTPClient: &http.Client{}, AI: NewAIHandler(e.db, &config.Config{})}
	g := e.r.Group("/api/v1/inbox", middleware.JWTAuth(e.cfg.JWTSecret), middleware.Tenancy(e.db, true), middleware.RequireFeature(models.FeatureInbox))
	g.POST("/translate", h.TranslateChat)
	g.PUT("/conversations/:id/lang", h.SetCustomerLang)
	g.PUT("/conversations/:id/assign", h.AssignConversation)
	g.PUT("/settings", h.SaveInboxSettings)
	translateLimiter.Lock()
	translateLimiter.hits = map[uint][]time.Time{}
	translateLimiter.max = translatePerHour
	translateLimiter.Unlock()
	return e, h
}

func TestTranslateChatBatchCacheAndCustomerLang(t *testing.T) {
	f := &fakeChatAI{}
	e, h := newTranslateCRMEnv(t, f)
	aID, aTok := e.register("Chủ A", "a@tr.vn")
	bID, bTok := e.register("Chủ B", "b@tr.vn")
	conv := e.addConversation(aID, "PA", "u1")
	cB := e.addConversation(bID, "PB", "ub")
	call := func(tok string, body map[string]any) (int, map[string]any) {
		return e.call(tok, "POST", "/api/v1/inbox/translate", body)
	}
	items := func(out map[string]any) []map[string]any {
		var res []map[string]any
		for _, v := range out["translations"].([]any) {
			res = append(res, v.(map[string]any))
		}
		return res
	}

	// Lô gồm tin tiếng Anh, tiếng Việt (đã đúng ngôn ngữ đích) và tin rỗng
	code, out := call(aTok, map[string]any{"target": "vi", "conversation_id": conv, "role": "customer", "texts": []string{"Xin chào shop", "", "hello, do you ship to Germany?"}})
	if code != 200 {
		t.Fatalf("dịch: %d %v", code, out)
	}
	it := items(out)
	if it[0]["same"] != true || it[0]["text"] != "Xin chào shop" || it[0]["detected"] != "vi" {
		t.Errorf("tin đã là tiếng Việt: %v", it[0])
	}
	if it[1]["same"] != true || it[1]["text"] != "" {
		t.Errorf("tin rỗng: %v", it[1])
	}
	if it[2]["same"] != false || it[2]["detected"] != "en" || it[2]["text"] != "[Vietnamese] hello, do you ship to Germany?" {
		t.Errorf("tin tiếng Anh: %v", it[2])
	}
	if f.calls() != 1 || len(f.batches[0]) != 2 || f.targets[0] != "Vietnamese" {
		t.Errorf("một lần gọi AI cho cả lô (bỏ tin rỗng): calls=%d batch=%v target=%v", f.calls(), f.batches, f.targets)
	}
	var cv models.Conversation
	e.db.First(&cv, conv)
	if cv.CustomerLang != "en" {
		t.Errorf("phải nhớ ngôn ngữ khách = en, có %q", cv.CustomerLang)
	}

	// Dịch lại đúng các tin đó: lấy từ bộ nhớ, không gọi AI; có thêm tin mới thì chỉ gửi tin mới
	if code, _ = call(aTok, map[string]any{"target": "vi", "texts": []string{"hello, do you ship to Germany?", "Xin chào shop"}}); code != 200 || f.calls() != 1 {
		t.Errorf("lấy từ bộ nhớ: %d, gọi AI %d lần", code, f.calls())
	}
	code, out = call(aTok, map[string]any{"target": "vi", "texts": []string{"hello, do you ship to Germany?", "how much is shipping?"}})
	if code != 200 || f.calls() != 2 || len(f.batches[1]) != 1 {
		t.Fatalf("chỉ gửi tin mới: %d calls=%d batches=%v", code, f.calls(), f.batches)
	}
	for _, v := range f.batches[1] {
		if v != "how much is shipping?" {
			t.Errorf("gửi nhầm tin đã dịch: %v", f.batches[1])
		}
	}
	// Cùng văn bản, ngôn ngữ đích khác → dịch riêng
	if code, out = call(aTok, map[string]any{"target": "en", "texts": []string{"Xin chào shop"}}); code != 200 || f.calls() != 3 || items(out)[0]["text"] != "[English] Xin chào shop" {
		t.Errorf("đích khác: %d %v", code, out)
	}

	// Dịch tin nhân viên (role khác) không đổi ngôn ngữ khách
	call(aTok, map[string]any{"target": "de", "conversation_id": conv, "role": "staff", "texts": []string{"Chúng tôi có giao hàng"}})
	e.db.First(&cv, conv)
	if cv.CustomerLang != "en" {
		t.Errorf("dịch tin nhân viên làm đổi ngôn ngữ khách: %q", cv.CustomerLang)
	}

	// AI bỏ sót một câu → hỏi lại riêng phần thiếu
	f.mu.Lock()
	f.dropOnce, f.batches, f.targets = "t0", nil, nil
	f.mu.Unlock()
	code, out = call(aTok, map[string]any{"target": "vi", "texts": []string{"one message", "second message"}})
	if code != 200 || f.calls() != 2 {
		t.Fatalf("AI bỏ sót: %d calls=%d", code, f.calls())
	}
	for _, x := range items(out) {
		if x["failed"] == true || x["text"] == "" {
			t.Errorf("phải dịch đủ sau khi hỏi lại: %v", items(out))
		}
	}

	// Kiểm tra đầu vào
	if code, _ = call(aTok, map[string]any{"target": "xx", "texts": []string{"a"}}); code != 400 {
		t.Errorf("ngôn ngữ lạ: %d", code)
	}
	if code, _ = call(aTok, map[string]any{"target": "vi", "texts": []string{}}); code != 400 {
		t.Errorf("không có tin: %d", code)
	}
	many := make([]string, translateMaxTexts+1)
	if code, _ = call(aTok, map[string]any{"target": "vi", "texts": many}); code != 400 {
		t.Errorf("quá nhiều tin: %d", code)
	}
	if code, _ = call(aTok, map[string]any{"target": "vi", "conversation_id": cB, "texts": []string{"x"}}); code != 404 {
		t.Errorf("hội thoại của khách hàng khác: %d", code)
	}
	if code, _ = call(bTok, map[string]any{"target": "vi", "conversation_id": conv, "role": "customer", "texts": []string{"hello"}}); code != 404 {
		t.Errorf("B dịch trong hội thoại của A: %d", code)
	}

	// AI trả sai định dạng
	f.mu.Lock()
	f.bad, f.dropOnce = true, ""
	f.mu.Unlock()
	if code, _ = call(aTok, map[string]any{"target": "vi", "texts": []string{"a brand new text"}}); code != 502 {
		t.Errorf("AI sai định dạng: %d", code)
	}
	f.mu.Lock()
	f.bad = false
	f.mu.Unlock()

	// Giới hạn lượt gọi AI / giờ: tin đã có trong bộ nhớ vẫn dịch được
	translateLimiter.Lock()
	translateLimiter.hits, translateLimiter.max = map[uint][]time.Time{}, 2
	translateLimiter.Unlock()
	got429 := false
	for i := 0; i < 4; i++ {
		if code, _ = call(aTok, map[string]any{"target": "vi", "texts": []string{fmt.Sprintf("fresh text number %d", i)}}); code == 429 {
			got429 = true
			break
		}
	}
	if !got429 {
		t.Error("phải chặn khi hết lượt dịch trong giờ")
	}
	if code, _ = call(aTok, map[string]any{"target": "vi", "texts": []string{"hello, do you ship to Germany?"}}); code != 200 {
		t.Errorf("tin đã nhớ vẫn dịch được khi hết lượt: %d", code)
	}

	// Chưa cấu hình AI
	h.AI = nil
	if code, _ = call(aTok, map[string]any{"target": "vi", "texts": []string{"x"}}); code != 503 {
		t.Errorf("chưa có AI: %d", code)
	}
}

func TestSetCustomerLangAndCacheStoresNoSourceText(t *testing.T) {
	f := &fakeChatAI{}
	e, _ := newTranslateCRMEnv(t, f)
	aID, aTok := e.register("Chủ A", "a@tr.vn")
	_, bTok := e.register("Chủ B", "b@tr.vn")
	conv := e.addConversation(aID, "PA", "u1")
	path := fmt.Sprintf("/api/v1/inbox/conversations/%d/lang", conv)

	if code, out := e.call(aTok, "PUT", path, map[string]any{"lang": "EN-us"}); code != 200 || out["customer_lang"] != "en" {
		t.Errorf("đặt tay: %d %v", code, out)
	}
	if code, _ := e.call(aTok, "PUT", path, map[string]any{"lang": "klingon"}); code != 400 {
		t.Errorf("ngôn ngữ lạ: %d", code)
	}
	if code, _ := e.call(bTok, "PUT", path, map[string]any{"lang": "de"}); code != 404 {
		t.Errorf("khách hàng khác: %d", code)
	}
	if code, out := e.call(aTok, "PUT", path, map[string]any{"lang": ""}); code != 200 || out["customer_lang"] != "" {
		t.Errorf("xoá: %d %v", code, out)
	}

	// Bộ nhớ chỉ giữ băm của văn bản gốc + bản dịch (bảng không có cột chứa văn bản gốc của khách)
	e.call(aTok, "POST", "/api/v1/inbox/translate", map[string]any{"target": "vi", "texts": []string{"my phone is 0912345678"}})
	var rows []ChatTranslation
	e.db.Find(&rows)
	if len(rows) != 1 || rows[0].Hash != chatTextHash("my phone is 0912345678") {
		t.Fatalf("bộ nhớ dịch: %+v", rows)
	}
	if len(rows[0].Hash) != 64 {
		t.Errorf("băm: %q", rows[0].Hash)
	}
}
