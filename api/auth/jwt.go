// 本文件按用途派生独立的 JWT 签名密钥，身份与权限仍由数据库决定。
package auth

import (
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"time"

	"github.com/golang-jwt/jwt/v5"
)

const (
	// ConsoleAudience 限定登录凭证只能访问工作台。
	ConsoleAudience = "pi-las-console"
	// ClientAudience 限定程序凭证只能访问客户 API。
	ClientAudience = "pi-las-client"
)

// JWT 只签发和验证指定受众的令牌。
type JWT struct {
	key      []byte
	audience string
}

// NewJWT 从本实例的持久密钥派生用途隔离的签名密钥。
func NewJWT(root [32]byte, audience string) *JWT {
	key, err := hkdf.Key(sha256.New, root[:], nil, "pi-las/jwt/v1/"+audience, 32)
	if err != nil {
		panic(err) // 固定 32 字节输出在 HKDF-SHA256 的长度限制内。
	}
	return &JWT{key: key, audience: audience}
}

// Issue 每次签发使用随机编号，同一秒的并发登录也独立。
func (s *JWT) Issue(subject string, expires time.Time) (string, error) {
	var id [32]byte
	if _, err := rand.Read(id[:]); err != nil {
		return "", err
	}
	now := jwt.NewNumericDate(time.Now())
	claims := jwt.RegisteredClaims{
		Issuer: "pi-las", Audience: jwt.ClaimStrings{s.audience}, Subject: subject, ID: hex.EncodeToString(id[:]),
		IssuedAt: now, NotBefore: now, ExpiresAt: jwt.NewNumericDate(expires),
	}
	return jwt.NewWithClaims(jwt.SigningMethodHS256, claims).SignedString(s.key)
}

// Subject 校验签名、用途与时间。空值表示无效，不将解析错误返回调用方。
func (s *JWT) Subject(raw string) string {
	if len(raw) == 0 || len(raw) > 2048 {
		return ""
	}
	var claims jwt.RegisteredClaims
	_, err := jwt.ParseWithClaims(raw, &claims, func(*jwt.Token) (any, error) { return s.key, nil },
		jwt.WithValidMethods([]string{"HS256"}), jwt.WithIssuer("pi-las"), jwt.WithAudience(s.audience),
		jwt.WithExpirationRequired(), jwt.WithIssuedAt(), jwt.WithStrictDecoding())
	if err != nil || claims.ID == "" || claims.IssuedAt == nil || claims.NotBefore == nil {
		return ""
	}
	return claims.Subject
}
