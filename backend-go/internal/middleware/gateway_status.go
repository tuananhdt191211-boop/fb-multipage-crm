package middleware

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

type gatewayWriter struct{ gin.ResponseWriter }

func (w gatewayWriter) WriteHeader(code int) {
	if code == http.StatusBadGateway || code == http.StatusGatewayTimeout {
		code = http.StatusInternalServerError
	}
	w.ResponseWriter.WriteHeader(code)
}

// KeepGatewayErrors đổi 502 / 504 của ứng dụng thành 500. Render đứng sau Cloudflare, mà Cloudflare thay cả nội dung lẫn header CORS
// của 502 / 504 bằng trang lỗi riêng, nên trình duyệt không đọc được lý do ("Facebook báo lỗi: ...") trong {"error": "..."}.
// https://developers.cloudflare.com/support/troubleshooting/http-status-codes/cloudflare-5xx-errors/error-502-504/
func KeepGatewayErrors() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Writer = gatewayWriter{c.Writer}
		c.Next()
	}
}
