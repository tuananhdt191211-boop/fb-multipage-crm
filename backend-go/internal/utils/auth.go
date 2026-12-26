package utils

import (
    "crypto/rand"
    "encoding/base64"
    "errors"
    "time"

    "github.com/golang-jwt/jwt/v5"
    "golang.org/x/crypto/bcrypt"
)

// SessionTTL: phiên đăng nhập hết hạn sau từng này ngày KHÔNG dùng. Còn dùng thì /auth/me cấp token mới (xem RenewJWT).
const SessionTTL = 30 * 24 * time.Hour

// sessionRenewAfter: token cũ hơn mức này thì /auth/me cấp token mới, để không phải ký lại mỗi lần tải trang.
const sessionRenewAfter = 24 * time.Hour

type Claims struct {
    UserID     int64  `json:"user_id"`
    SystemRole string `json:"system_role"`
    jwt.RegisteredClaims
}

func HashPassword(password string) (string, error) {
    hashed, err := bcrypt.GenerateFromPassword([]byte(password), bcrypt.DefaultCost)
    return string(hashed), err
}

func CheckPassword(hash, password string) bool {
    if hash == "" {
        return false
    }
    return bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) == nil
}

func GenerateJWT(userID int64, role, secret string) (string, error) {
    claims := Claims{
        UserID:     userID,
        SystemRole: role,
        RegisteredClaims: jwt.RegisteredClaims{
            ExpiresAt: jwt.NewNumericDate(time.Now().Add(SessionTTL)),
            IssuedAt:  jwt.NewNumericDate(time.Now()),
        },
    }
    return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString([]byte(secret))
}

// RenewJWT cấp token mới khi token đang dùng đã quá một ngày; chưa tới lúc thì trả chuỗi rỗng.
func RenewJWT(issuedAt time.Time, userID int64, role, secret string) string {
    if time.Since(issuedAt) < sessionRenewAfter {
        return ""
    }
    token, err := GenerateJWT(userID, role, secret)
    if err != nil {
        return ""
    }
    return token
}

func ParseJWT(tokenStr, secret string) (*Claims, error) {
    token, err := jwt.ParseWithClaims(tokenStr, &Claims{}, func(t *jwt.Token) (any, error) {
        return []byte(secret), nil
    })
    if err != nil || !token.Valid {
        return nil, errors.New("token không hợp lệ hoặc đã hết hạn")
    }
    claims, ok := token.Claims.(*Claims)
    if !ok {
        return nil, errors.New("không thể đọc thông tin token")
    }
    return claims, nil
}

func RandomState() string {
    b := make([]byte, 24)
    _, _ = rand.Read(b)
    return base64.URLEncoding.EncodeToString(b)
}