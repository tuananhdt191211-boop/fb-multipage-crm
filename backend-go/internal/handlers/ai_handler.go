package handlers

import (
	"bytes"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"

	"fb-multipage-crm/internal/config"
	"fb-multipage-crm/internal/models"

	"github.com/gin-gonic/gin"
	"gorm.io/gorm"
)

// SystemAIConfig lưu cấu hình AI động trong Database (ưu tiên hơn file .env)
type SystemAIConfig struct {
	ID      uint   `gorm:"primaryKey" json:"id"`
	BaseURL string `gorm:"type:text" json:"base_url"`
	APIKeys string `gorm:"type:text" json:"api_keys"`
	Model   string `gorm:"type:varchar(150)" json:"model"`
	// Provider là nhà cung cấp đang được dùng (gemini/groq/openai/custom); BaseURL/APIKeys/Model ở trên
	// luôn là bản sao cấu hình của nhà cung cấp này nên mọi chỗ gọi AI vẫn đọc như cũ.
	Provider string `gorm:"type:varchar(40)" json:"provider"`
	// Profiles là JSON {nhà cung cấp -> aiProfile}: mỗi nhà cung cấp giữ key/model/URL riêng,
	// để bấm đổi giữa Gemini / Groq / OpenAI không làm lẫn key của nhau.
	Profiles  string    `gorm:"type:text" json:"-"`
	UpdatedAt time.Time `json:"updated_at"`
}

// aiProfile là cấu hình riêng của một nhà cung cấp AI.
type aiProfile struct {
	TTSModel string `json:"tts_model,omitempty"`
	TTSVoice string `json:"tts_voice,omitempty"`
	BaseURL  string `json:"base_url"`
	APIKeys  string `json:"api_keys"`
	Model    string `json:"model"`
}

type aiProviderDefault struct{ baseURL, model string }

// aiProviderDefaults: URL và model mặc định của từng nhà cung cấp có sẵn nút chọn nhanh.
var aiProviderDefaults = map[string]aiProviderDefault{
	"gemini": {"https://generativelanguage.googleapis.com/v1beta/openai", "gemini-3.5-flash-lite"},
	"groq":   {"https://api.groq.com/openai/v1", "llama-3.3-70b-versatile"},
	"openai": {"https://api.openai.com/v1", "gpt-4o-mini"},
}

// aiProviderOf đoán nhà cung cấp từ Base URL; URL lạ (OpenRouter, Ollama...) thuộc "custom".
func aiProviderOf(baseURL string) string {
	u := strings.ToLower(baseURL)
	switch {
	case strings.Contains(u, "generativelanguage.googleapis.com"):
		return "gemini"
	case strings.Contains(u, "api.groq.com"):
		return "groq"
	case strings.Contains(u, "api.openai.com"):
		return "openai"
	}
	return "custom"
}

// splitAIKeys tách danh sách key (chấp nhận dấu phẩy, xuống dòng) và bỏ phần trống.
func splitAIKeys(raw string) []string {
	raw = strings.NewReplacer("\r", ",", "\n", ",").Replace(raw)
	var keys []string
	for _, k := range strings.Split(raw, ",") {
		if t := strings.TrimSpace(k); t != "" {
			keys = append(keys, t)
		}
	}
	return keys
}

// profileMap đọc cấu hình theo từng nhà cung cấp. Bản cũ chỉ có một cấu hình chung (chưa có Profiles)
// thì được xếp vào đúng ô nhà cung cấp của nó, để người dùng cũ không mất key.
func (c *SystemAIConfig) profileMap() map[string]aiProfile {
	m := map[string]aiProfile{}
	if strings.TrimSpace(c.Profiles) != "" {
		_ = json.Unmarshal([]byte(c.Profiles), &m)
	}
	if strings.TrimSpace(c.APIKeys) != "" {
		p := c.Provider
		if p == "" {
			p = aiProviderOf(c.BaseURL)
		}
		if _, ok := m[p]; !ok {
			m[p] = aiProfile{BaseURL: c.BaseURL, APIKeys: c.APIKeys, Model: c.Model}
		}
	}
	return m
}

type AIHandler struct {
	DB         *gorm.DB
	Cfg        *config.Config
	HTTPClient *http.Client
}

func NewAIHandler(db *gorm.DB, cfg *config.Config) *AIHandler {
	_ = db.AutoMigrate(&models.PageAISetting{}, &SystemAIConfig{})
	return &AIHandler{
		DB:  db,
		Cfg: cfg,
		HTTPClient: &http.Client{
			Timeout:   30 * time.Second,
			Transport: &http.Transport{Proxy: nil},
		},
	}
}

// markdownLinkRe khớp liên kết markdown dạng [chữ](url) — hay bị dán nhầm vào ô Base URL
// khi copy từ chat/tài liệu, khiến URL gọi AI thành "[https://...](https://...)/chat/completions".
var markdownLinkRe = regexp.MustCompile(`\[[^\]]*\]\(\s*([^)\s]+)\s*\)`)

// normalizeAIBaseURL làm sạch Base URL của nhà cung cấp AI: bóc liên kết markdown,
// bỏ dấu ngoặc/nháy bao quanh, khoảng trắng và dấu "/" ở cuối.
func normalizeAIBaseURL(raw string) string {
	s := strings.TrimSpace(raw)
	if m := markdownLinkRe.FindStringSubmatch(s); m != nil {
		s = m[1]
	}
	s = strings.Trim(s, " \t\r\n<>\"'`")
	return strings.TrimRight(s, "/")
}

func (h *AIHandler) resolveAIConfig() (baseURL string, apiKeys []string, model string) {
	// 1. Ưu tiên đọc cấu hình đã lưu từ giao diện web trong Database
	var dbCfg SystemAIConfig
	if h.DB != nil {
		if err := h.DB.First(&dbCfg, 1).Error; err == nil && strings.TrimSpace(dbCfg.APIKeys) != "" {
			baseURL = normalizeAIBaseURL(dbCfg.BaseURL)
			model = strings.TrimSpace(dbCfg.Model)
			for _, k := range strings.Split(dbCfg.APIKeys, ",") {
				if trimmed := strings.TrimSpace(k); trimmed != "" {
					apiKeys = append(apiKeys, trimmed)
				}
			}
		}
	}

	// 2. Nếu Database chưa cấu hình thì đọc từ file .env
	if len(apiKeys) == 0 {
		if baseURL == "" {
			baseURL = normalizeAIBaseURL(os.Getenv("AI_BASE_URL"))
		}
		if model == "" {
			model = strings.TrimSpace(os.Getenv("AI_MODEL"))
		}
		rawKeyStr := strings.TrimSpace(os.Getenv("AI_API_KEY"))

		if rawKeyStr == "" && h.Cfg != nil {
			rawKeyStr = strings.TrimSpace(h.Cfg.GeminiAPIKey)
			if baseURL == "" {
				baseURL = "https://generativelanguage.googleapis.com/v1beta/openai"
			}
			if model == "" {
				model = "gemini-3.5-flash-lite"
			}
		}

		for _, k := range strings.Split(rawKeyStr, ",") {
			if trimmed := strings.TrimSpace(k); trimmed != "" {
				apiKeys = append(apiKeys, trimmed)
			}
		}
	}

	if baseURL == "" {
		baseURL = "https://generativelanguage.googleapis.com/v1beta/openai"
	}
	if model == "" {
		model = "gemini-3.5-flash-lite"
	}

	// Cho phép Ollama local chạy không cần API key
	if len(apiKeys) == 0 && (strings.Contains(baseURL, "localhost") || strings.Contains(baseURL, "127.0.0.1")) {
		apiKeys = []string{"ollama-local"}
	}
	return baseURL, apiKeys, model
}

// GetGlobalAIConfig lấy cấu hình AI hiện tại hiển thị lên giao diện cài đặt
func (h *AIHandler) GetGlobalAIConfig(c *gin.Context) {
	baseURL, apiKeys, model := h.resolveAIConfig()
	rawKeys := strings.Join(apiKeys, ", ")
	if rawKeys == "ollama-local" {
		rawKeys = ""
	}

	// Cấu hình riêng của từng nhà cung cấp + nhà cung cấp đang dùng
	var dbCfg SystemAIConfig
	profiles := map[string]aiProfile{}
	active := ""
	if h.DB != nil && h.DB.First(&dbCfg, 1).Error == nil {
		profiles = dbCfg.profileMap()
		active = dbCfg.Provider
	}
	if active == "" {
		active = aiProviderOf(baseURL)
	}
	if _, ok := profiles[active]; !ok && len(apiKeys) > 0 { // cấu hình lấy từ .env
		profiles[active] = aiProfile{BaseURL: baseURL, APIKeys: rawKeys, Model: model}
	}
	for id, p := range profiles {
		p.APIKeys = strings.Join(splitAIKeys(p.APIKeys), ", ")
		profiles[id] = p
	}

	c.JSON(http.StatusOK, gin.H{
		"base_url":  baseURL,
		"api_keys":  rawKeys,
		"model":     model,
		"key_count": len(apiKeys),
		"provider":  active,
		"profiles":  profiles,
	})
}

// SaveGlobalAIConfig lưu API Key mới từ giao diện vào Database (áp dụng ngay lập tức)
func (h *AIHandler) SaveGlobalAIConfig(c *gin.Context) {
	var req struct {
		Provider string  `json:"provider"`
		TTSModel *string `json:"tts_model"`
		TTSVoice *string `json:"tts_voice"`
		BaseURL  string  `json:"base_url"`
		APIKeys  string  `json:"api_keys"`
		Model    string  `json:"model"`
	}
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu cấu hình không hợp lệ"})
		return
	}

	// Chuẩn hóa danh sách key (chấp nhận cả xuống dòng hoặc dấu phẩy)
	cleanKeys := splitAIKeys(req.APIKeys)
	if len(cleanKeys) == 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Vui lòng nhập ít nhất 1 mã API Key hợp lệ"})
		return
	}

	// Nhà cung cấp: giao diện gửi lên; bản cũ không gửi thì đoán theo Base URL
	baseURL := normalizeAIBaseURL(req.BaseURL)
	provider := strings.ToLower(strings.TrimSpace(req.Provider))
	if provider == "" {
		provider = aiProviderOf(baseURL)
	}
	def, known := aiProviderDefaults[provider]
	if !known {
		provider = "custom"
	}
	if baseURL == "" && known {
		baseURL = def.baseURL
	}
	if !strings.HasPrefix(baseURL, "http://") && !strings.HasPrefix(baseURL, "https://") {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Base URL phải bắt đầu bằng http:// hoặc https:// (ví dụ: https://api.openai.com/v1)"})
		return
	}
	model := strings.TrimSpace(req.Model)
	if model == "" {
		model = def.model
	}
	if model == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Vui lòng nhập tên Model AI"})
		return
	}

	// Ghi cấu hình vào ô của nhà cung cấp này (giữ nguyên key của các nhà khác) và đặt làm nhà đang dùng
	var cfg SystemAIConfig
	_ = h.DB.First(&cfg, 1)
	profiles := cfg.profileMap()
	profile := profiles[provider]
	if req.TTSModel != nil || req.TTSVoice != nil {
		if req.TTSModel == nil || req.TTSVoice == nil {
			c.JSON(400, gin.H{"error": "studio_invalid_voice"})
			return
		}
		profile.TTSModel = strings.TrimSpace(*req.TTSModel)
		profile.TTSVoice = strings.TrimSpace(*req.TTSVoice)
		if (profile.TTSModel == "") != (profile.TTSVoice == "") || len(profile.TTSModel) > 128 || len(profile.TTSVoice) > 128 || strings.ContainsAny(profile.TTSModel+profile.TTSVoice, "\r\n\x00") {
			c.JSON(400, gin.H{"error": "studio_invalid_voice"})
			return
		}
	}
	profile.BaseURL, profile.APIKeys, profile.Model = baseURL, strings.Join(cleanKeys, ","), model
	profiles[provider] = profile
	profilesJSON, _ := json.Marshal(profiles)
	cfg = SystemAIConfig{
		ID:       1,
		BaseURL:  baseURL,
		APIKeys:  strings.Join(cleanKeys, ","),
		Model:    model,
		Provider: provider,
		Profiles: string(profilesJSON),
	}
	if err := h.DB.Save(&cfg).Error; err != nil {
		c.JSON(http.StatusInternalServerError, gin.H{"error": "Không thể lưu cấu hình vào Database"})
		return
	}

	c.JSON(http.StatusOK, gin.H{
		"message":   fmt.Sprintf("Đã lưu thành công %d API Key! Hệ thống đã áp dụng ngay.", len(cleanKeys)),
		"key_count": len(cleanKeys),
	})
}

// TestGlobalAIConfig kiểm tra thử kết nối AI ngay sau khi nhập key
func (h *AIHandler) TestGlobalAIConfig(c *gin.Context) {
	reply, err := h.callUniversalChatAI(
		"Bạn là trợ lý kiểm tra hệ thống.",
		"Trả lời ngắn gọn 1 câu tiếng Việt: Kết nối AI thành công!",
		false,
	)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"message": "Kết nối AI hoạt động tốt!",
		"reply":   reply,
	})
}

type chatMessagePayload struct {
	Role    string `json:"role"`
	Content any    `json:"content"` // chuỗi, hoặc danh sách phần {type: text | image_url | input_audio}
}

func (h *AIHandler) callUniversalChatAI(systemPrompt, userPrompt string, jsonMode bool) (string, error) {
	return h.callChatAI(systemPrompt, userPrompt, jsonMode)
}

// callChatAI như callUniversalChatAI nhưng userContent có thể kèm hình và tiếng
func (h *AIHandler) callChatAI(systemPrompt string, userContent any, jsonMode bool) (string, error) {
	baseURL, apiKeys, model := h.resolveAIConfig()
	if len(apiKeys) == 0 {
		return "", fmt.Errorf("chưa cấu hình API Key AI. Hãy bấm nút Cài đặt API Key để thêm mã")
	}

	messages := []chatMessagePayload{}
	if strings.TrimSpace(systemPrompt) != "" {
		messages = append(messages, chatMessagePayload{Role: "system", Content: systemPrompt})
	}
	messages = append(messages, chatMessagePayload{Role: "user", Content: userContent})

	// Danh sách model thử lần lượt: model chính trước, nếu 503 quá tải thì tự đổi sang model dự phòng
	modelsToTry := []string{model}
	if strings.Contains(baseURL, "generativelanguage.googleapis.com") {
		for _, fallbackM := range []string{"gemini-2.5-flash", "gemini-2.5-flash-lite", "gemini-2.0-flash"} {
			if fallbackM != model {
				modelsToTry = append(modelsToTry, fallbackM)
			}
		}
	}

	endpoint := baseURL + "/chat/completions"
	referer := strings.TrimSpace(os.Getenv("FRONTEND_URL"))
	if referer == "" {
		referer = "http://localhost:5173"
	}

	var lastErr error

	for _, currentModel := range modelsToTry {
		reqPayload := map[string]interface{}{
			"model":       currentModel,
			"messages":    messages,
			"temperature": 0.75,
		}
		if jsonMode && !strings.Contains(baseURL, "openrouter.ai") {
			reqPayload["response_format"] = map[string]string{"type": "json_object"}
		}
		bodyBytes, _ := json.Marshal(reqPayload)

		for idx, apiKey := range apiKeys {
			for attempt := 1; attempt <= 3; attempt++ {
				req, err := http.NewRequest(http.MethodPost, endpoint, bytes.NewBuffer(bodyBytes))
				if err != nil {
					return "", err
				}
				req.Header.Set("Content-Type", "application/json")
				req.Header.Set("Authorization", "Bearer "+apiKey)
				req.Header.Set("HTTP-Referer", referer)
				req.Header.Set("X-Title", "PagePilot CRM")
				req.Header.Set("User-Agent", "PagePilot-CRM/1.0")

				resp, err := h.HTTPClient.Do(req)
				if err != nil {
					lastErr = fmt.Errorf("lỗi kết nối AI (%s): %v", currentModel, err)
					log.Printf("[AI][URL: %s][Model: %s][Key #%d][Attempt %d] %v", endpoint, currentModel, idx+1, attempt, lastErr)
					time.Sleep(time.Duration(attempt) * 1500 * time.Millisecond)
					continue
				}

				respData, _ := io.ReadAll(resp.Body)
				resp.Body.Close()

				// Nếu server quá tải (503/502/504) hoặc rate limit (429), đợi ngắn rồi retry ngay
				if resp.StatusCode == http.StatusServiceUnavailable ||
					resp.StatusCode == http.StatusBadGateway ||
					resp.StatusCode == http.StatusGatewayTimeout {
					lastErr = fmt.Errorf("Model %s đang quá tải (HTTP %d), đang thử lại...", currentModel, resp.StatusCode)
					log.Printf("[AI][Model: %s][Key #%d][Attempt %d] HTTP %d", currentModel, idx+1, attempt, resp.StatusCode)
					time.Sleep(time.Duration(attempt) * 1500 * time.Millisecond)
					continue
				}

				if resp.StatusCode == http.StatusTooManyRequests {
					lastErr = fmt.Errorf("API Key #%d chạm giới hạn lượt gọi (429)", idx+1)
					break // Chuyển sang key tiếp theo
				}

				var chatResp struct {
					Choices []struct {
						Message struct {
							Content string `json:"content"`
						} `json:"message"`
					} `json:"choices"`
					Error *struct {
						Message string      `json:"message"`
						Code    interface{} `json:"code"`
					} `json:"error"`
				}

				if err := json.Unmarshal(respData, &chatResp); err != nil {
					lastErr = fmt.Errorf("phản hồi AI không hợp lệ (HTTP %d): %s", resp.StatusCode, string(respData))
					log.Printf("[AI][URL: %s] %v", endpoint, lastErr)
					break
				}

				if chatResp.Error != nil || resp.StatusCode >= 400 {
					errMsg := fmt.Sprintf("HTTP %d", resp.StatusCode)
					if chatResp.Error != nil && chatResp.Error.Message != "" {
						errMsg = chatResp.Error.Message
					}
					lastErr = fmt.Errorf("AI báo lỗi (%d): %s", resp.StatusCode, errMsg)
					log.Printf("[AI][URL: %s][Model: %s][Key #%d] %v", endpoint, currentModel, idx+1, lastErr)
					break
				}

				if len(chatResp.Choices) > 0 {
					replyText := strings.TrimSpace(chatResp.Choices[0].Message.Content)
					if replyText != "" {
						return replyText, nil
					}
				}
				lastErr = fmt.Errorf("AI trả về nội dung rỗng")
			}
		}
	}

	if lastErr != nil && strings.Contains(lastErr.Error(), "(429)") {
		return "", fmt.Errorf("Tất cả API Key đã chạm giới hạn lượt gọi (429). Hãy mở Cài đặt AI để thêm key dự phòng.")
	}
	return "", lastErr
}

// ListAllPageSettings trả về danh sách nhãn sản phẩm & màu sắc của tất cả Fanpage
func (h *AIHandler) ListAllPageSettings(c *gin.Context) {
	var settings []models.PageAISetting
	_ = h.DB.Where("page_id IN (?)", wsPageIDs(h.DB, wsID(c))).Find(&settings).Error
	c.JSON(http.StatusOK, gin.H{"settings": settings})
}

func (h *AIHandler) GetPageSetting(c *gin.Context) {
	pageID := strings.TrimSpace(c.Param("page_id"))
	if _, ok := ownedPage(h.DB, wsID(c), pageID); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy Fanpage"})
		return
	}
	var setting models.PageAISetting
	res := h.DB.Where("page_id = ?", pageID).Limit(1).Find(&setting)
	if res.Error != nil || res.RowsAffected == 0 {
		setting = models.PageAISetting{
			PageID:       pageID,
			Enabled:      true,
			AutoReply:    false,
			TagColor:     "emerald",
			Tone:         "Thân thiện, nhiệt tình, xưng em - anh/chị, ngắn gọn tự nhiên",
			SystemPrompt: "Tư vấn sản phẩm rõ ràng, hỏi thăm nhu cầu và xin số điện thoại/địa chỉ khi khách muốn đặt hàng.",
		}
	}
	c.JSON(http.StatusOK, gin.H{"setting": setting})
}

type updateAISettingReq struct {
	Enabled      bool   `json:"enabled"`
	AutoReply    bool   `json:"auto_reply"`
	ProductTag   string `json:"product_tag"`
	TagColor     string `json:"tag_color"`
	QuickReplies string `json:"quick_replies"`
	Tone         string `json:"tone"`
	SystemPrompt string `json:"system_prompt"`
}

func (h *AIHandler) SavePageSetting(c *gin.Context) {
	pageID := strings.TrimSpace(c.Param("page_id"))
	if _, ok := ownedPage(h.DB, wsID(c), pageID); !ok {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy Fanpage"})
		return
	}
	var req updateAISettingReq
	if err := c.ShouldBindJSON(&req); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Dữ liệu cấu hình AI không hợp lệ"})
		return
	}

	var setting models.PageAISetting
	res := h.DB.Where("page_id = ?", pageID).Limit(1).Find(&setting)
	if res.RowsAffected == 0 {
		setting = models.PageAISetting{PageID: pageID}
	}
	setting.Enabled = req.Enabled
	setting.AutoReply = req.AutoReply
	setting.ProductTag = strings.TrimSpace(req.ProductTag)
	if strings.TrimSpace(req.TagColor) != "" {
		setting.TagColor = strings.TrimSpace(req.TagColor)
	}
	setting.QuickReplies = req.QuickReplies
	setting.Tone = strings.TrimSpace(req.Tone)
	setting.SystemPrompt = strings.TrimSpace(req.SystemPrompt)
	_ = h.DB.Save(&setting).Error

	c.JSON(http.StatusOK, gin.H{
		"message": "Đã lưu cấu hình sản phẩm, tin nhắn mẫu & AI cho Fanpage!",
		"setting": setting,
	})
}

func (h *AIHandler) GenerateReplyForConversation(conv models.Conversation) (string, error) {
	return h.GenerateReplyWithContext(conv, "", "")
}

func (h *AIHandler) GenerateReplyWithContext(conv models.Conversation, selectedMessage, customInstruction string) (string, error) {
	var setting models.PageAISetting
	_ = h.DB.Where("page_id = ?", conv.PageID).Limit(1).Find(&setting).Error

	productInfo := ""
	if strings.TrimSpace(setting.ProductTag) != "" {
		productInfo = fmt.Sprintf("Sản phẩm chính của Fanpage này: %s.\n", strings.TrimSpace(setting.ProductTag))
	}

	tone := setting.Tone
	if tone == "" {
		tone = "Thân thiện, lịch sự, xưng em - anh/chị, ngắn gọn dễ hiểu"
	}
	knowledge := setting.SystemPrompt
	if knowledge == "" {
		knowledge = "Hỗ trợ giải đáp thắc mắc của khách hàng và xin số điện thoại để tư vấn chi tiết."
	}

	var recentMsgs []models.Message
	_ = h.DB.Where("conversation_id = ?", conv.ID).Order("sent_at DESC, id DESC").Limit(15).Find(&recentMsgs).Error

	var transcript strings.Builder
	for i := len(recentMsgs) - 1; i >= 0; i-- {
		m := recentMsgs[i]
		roleLabel := "Khách hàng (" + conv.CustomerName + ")"
		if m.SenderType == "page" {
			roleLabel = "Nhân viên Fanpage"
		}
		text := m.Content
		if text == "" && m.AttachmentURL != "" {
			text = "[Khách gửi một hình ảnh]"
		}
		transcript.WriteString(fmt.Sprintf("- %s: %s\n", roleLabel, text))
	}

	focusBlock := ""
	if strings.TrimSpace(selectedMessage) != "" {
		focusBlock += fmt.Sprintf("\n[TIN NHẮN KHÁCH HÀNG ĐƯỢC CHỌN ĐỂ TRẢ LỜI TRỌNG TÂM]: \"%s\"", strings.TrimSpace(selectedMessage))
	}
	if strings.TrimSpace(customInstruction) != "" {
		focusBlock += fmt.Sprintf("\n[CHỈ ĐẠO / GỢI Ý CỦA NHÂN VIÊN TRỰC PAGE]: %s", strings.TrimSpace(customInstruction))
	}

	systemPrompt := fmt.Sprintf(`Bạn là nhân viên chăm sóc khách hàng của Fanpage "%s".
%sPhong cách giao tiếp: %s.
Thông tin sản phẩm, bảng giá và quy tắc tư vấn của shop:
%s
Quy tắc bắt buộc: Viết DUY NHẤT 1 câu trả lời tự nhiên để gửi ngay cho khách hàng. Không giải thích, không đặt trong dấu ngoặc kép, không tự bịa giá nếu không có trong thông tin shop hoặc chỉ đạo của nhân viên.`,
		conv.PageName,
		productInfo,
		tone,
		knowledge,
	)

	userPrompt := fmt.Sprintf(
		"Lịch sử hội thoại gần nhất với khách hàng \"%s\":\n%s%s\n\nHãy viết câu phản hồi tiếp theo:",
		conv.CustomerName,
		transcript.String(),
		focusBlock,
	)

	return h.callUniversalChatAI(systemPrompt, userPrompt, false)
}

func (h *AIHandler) SuggestReply(c *gin.Context) {
	convID, err := strconv.Atoi(c.Param("conversation_id"))
	if err != nil || convID <= 0 {
		c.JSON(http.StatusBadRequest, gin.H{"error": "ID hội thoại không hợp lệ"})
		return
	}

	var req struct {
		SelectedMessage string `json:"selected_message"`
		Instruction     string `json:"instruction"`
	}
	_ = c.ShouldBindJSON(&req)

	var conv models.Conversation
	if err := h.DB.Where("id = ? AND workspace_id = ?", convID, wsID(c)).First(&conv).Error; err != nil {
		c.JSON(http.StatusNotFound, gin.H{"error": "Không tìm thấy hội thoại"})
		return
	}

	replyText, err := h.GenerateReplyWithContext(conv, req.SelectedMessage, req.Instruction)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	c.JSON(http.StatusOK, gin.H{"reply": replyText})
}

type generateScriptReq struct {
	PageName    string `json:"page_name"`
	ProductName string `json:"product_name" binding:"required"`
	ExtraNotes  string `json:"extra_notes"`
}

func (h *AIHandler) GenerateSalesScript(c *gin.Context) {
	var req generateScriptReq
	if err := c.ShouldBindJSON(&req); err != nil || strings.TrimSpace(req.ProductName) == "" {
		c.JSON(http.StatusBadRequest, gin.H{"error": "Vui lòng nhập tên sản phẩm (ở ô Nhãn nhận diện sản phẩm) trước khi tạo kịch bản"})
		return
	}

	prod := strings.TrimSpace(req.ProductName)
	userPrompt := fmt.Sprintf(`Hãy tạo trọn bộ kịch bản tư vấn bán hàng và 4 tin nhắn mẫu cho Fanpage "%s" chuyên bán sản phẩm: "%s".
Ghi chú thêm của shop: %s

Trả về kết quả JSON chính xác theo cấu trúc sau (không thêm markdown):
{
  "tone": "Mô tả ngắn gọn giọng điệu xưng hô phù hợp ngành hàng (VD: Thân thiện, nhiệt tình, xưng em - anh/chị, tư vấn như chuyên gia)",
  "system_prompt": "Kịch bản tư vấn 4 bước rõ ràng cho AI: 1) Chào hỏi & hỏi nhu cầu sử dụng, 2) Nêu 3 điểm nổi bật của sản phẩm & gợi ý khung giá/ưu đãi, 3) Xử lý băn khoăn thường gặp (độ bền, bảo hành, ship), 4) Kêu gọi xin Số điện thoại + Địa chỉ để lên đơn.",
  "quick_replies": [
    {
      "title": "Chào khách mới",
      "category": "Chào hỏi",
      "keywords": "hi, hello, xin chào, shop ơi, tư vấn",
      "autoTrigger": true,
      "content": "Dạ em chào {customer_name} ạ! Cảm ơn mình đã quan tâm đến %s tại {page_name}. Mình đang tìm dòng dùng cho nhu cầu nào để em tư vấn mẫu phù hợp nhất ạ?"
    },
    {
      "title": "Báo giá & Ưu đãi",
      "category": "Báo giá",
      "keywords": "giá, bao nhiêu, bn, báo giá",
      "autoTrigger": true,
      "content": "Dạ mẫu %s bên em đang có chương trình ưu đãi giảm giá trực tiếp kèm miễn phí giao hàng toàn quốc ạ. Anh/chị để lại SĐT em gửi bảng giá chi tiết từng phiên bản nhé!"
    },
    {
      "title": "Chính sách bảo hành",
      "category": "Chính sách",
      "keywords": "bảo hành, đổi trả, ship, giao hàng",
      "autoTrigger": false,
      "content": "Dạ sản phẩm bên em được kiểm tra hàng trước khi thanh toán, bảo hành chính hãng 12 tháng và lỗi 1 đổi 1 trong 30 ngày nên {customer_name} hoàn toàn yên tâm ạ!"
    },
    {
      "title": "Xin thông tin chốt đơn",
      "category": "Chốt đơn",
      "keywords": "đặt hàng, lấy 1, chốt, mua",
      "autoTrigger": false,
      "content": "Dạ vâng ạ! Để em lên đơn ưu đãi cho {customer_name}, mình cho em xin Tên người nhận + Số điện thoại + Địa chỉ nhận hàng nhé ạ!"
    }
  ]
}`, req.PageName, prod, strings.TrimSpace(req.ExtraNotes), prod, prod)

	rawOut, err := h.callUniversalChatAI(
		"Bạn là chuyên gia xây dựng kịch bản chốt đơn Messenger thực chiến tại Việt Nam. Chỉ trả về JSON thuần túy, không giải thích thêm.",
		userPrompt,
		false,
	)
	if err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": err.Error()})
		return
	}

	rawOut = strings.TrimPrefix(rawOut, "```json")
	rawOut = strings.TrimPrefix(rawOut, "```")
	rawOut = strings.TrimSuffix(rawOut, "```")
	rawOut = strings.TrimSpace(rawOut)

	var parsed struct {
		Tone         string               `json:"tone"`
		SystemPrompt string               `json:"system_prompt"`
		QuickReplies []quickReplyTemplate `json:"quick_replies"`
	}
	if err := json.Unmarshal([]byte(rawOut), &parsed); err != nil {
		c.JSON(http.StatusBadRequest, gin.H{"error": "AI trả về định dạng JSON chưa chuẩn, vui lòng bấm thử lại."})
		return
	}

	for i := range parsed.QuickReplies {
		if parsed.QuickReplies[i].ID == "" {
			parsed.QuickReplies[i].ID = fmt.Sprintf("qr_ai_%d_%d", time.Now().UnixNano(), i)
		}
	}

	c.JSON(http.StatusOK, gin.H{
		"message":       "AI đã tạo xong kịch bản Sale & 4 mẫu tin nhắn cho sản phẩm!",
		"tone":          parsed.Tone,
		"system_prompt": parsed.SystemPrompt,
		"quick_replies": parsed.QuickReplies,
	})
}
