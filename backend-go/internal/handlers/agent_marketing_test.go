package handlers

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestAgentGeminiImage(t *testing.T) {
	calls := 0
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls++
		if r.Method != "POST" || r.URL.Path != "/models/test-image:generateContent" || r.Header.Get("x-goog-api-key") != "test-key" {
			t.Error("unexpected request")
		}
		var body map[string]any
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			t.Error(err)
		}
		if body["contents"] == nil || body["generationConfig"] == nil {
			t.Error("missing image request")
		}
		if calls > 1 {
			w.WriteHeader(429)
			return
		}
		json.NewEncoder(w).Encode(map[string]any{"candidates": []any{map[string]any{"content": map[string]any{"parts": []any{map[string]any{"inlineData": map[string]string{"data": base64.StdEncoding.EncodeToString(tinyPNG)}}}}}}})
	}))
	defer srv.Close()
	out, err := agentGeminiImage(context.Background(), srv.Client(), srv.URL, "test-image", "test-key", tinyPNG)
	if err != nil || len(out) == 0 {
		t.Fatalf("image missing: %v", err)
	}
	_, err = agentGeminiImage(context.Background(), srv.Client(), srv.URL, "test-image", "test-key", tinyPNG)
	if err == nil || calls != 2 {
		t.Fatal("paid request retried or error hidden")
	}
}
