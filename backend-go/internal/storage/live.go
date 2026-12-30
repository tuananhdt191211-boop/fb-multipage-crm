package storage

import "sync/atomic"

// Live giữ kho đang dùng và cho phép đổi ngay khi quản trị viên điền khoá trong app, không cần khởi động lại.
type Live struct{ p atomic.Pointer[S3] }

func NewLive(s *S3) *Live {
	l := &Live{}
	l.Set(s)
	return l
}

func (l *Live) Set(s *S3) { l.p.Store(s) }

// Get trả kho hiện tại; nil = chưa cấu hình. Các hàm của *S3 chịu được nil, phòng khi kho bị gỡ giữa lúc đang chạy.
func (l *Live) Get() *S3 {
	if l == nil {
		return nil
	}
	return l.p.Load()
}
