package middleware

import (
	"net/http/httptest"
	"strconv"
	"strings"
	"testing"

	"github.com/gin-gonic/gin"
)

func TestKeepGatewayErrors(t *testing.T) {
	gin.SetMode(gin.TestMode)
	r := gin.New()
	r.Use(KeepGatewayErrors())
	r.GET("/:code", func(c *gin.Context) {
		code, _ := strconv.Atoi(c.Param("code"))
		c.JSON(code, gin.H{"error": "Facebook báo lỗi: x"})
	})
	for in, want := range map[string]int{"200": 200, "400": 400, "429": 429, "502": 500, "503": 503, "504": 500} {
		w := httptest.NewRecorder()
		r.ServeHTTP(w, httptest.NewRequest("GET", "/"+in, nil))
		if w.Code != want || !strings.Contains(w.Body.String(), "Facebook báo lỗi: x") {
			t.Errorf("%s: %d %s, muốn %d", in, w.Code, w.Body, want)
		}
	}
}
