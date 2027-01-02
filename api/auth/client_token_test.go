package auth

import (
	"context"
	"testing"
	"time"
)

// tokenLookup 记录认证是否访问仓储，避免格式有误的凭证触发摘要查询。
type tokenLookup struct {
	called bool
	digest string
}

// ClientIdentity 返回固定客户身份并记录收到的摘要。
func (l *tokenLookup) ClientIdentity(_ context.Context, digest string) (Identity, error) {
	l.called = true
	l.digest = digest
	return Identity{Subject: "client", Kind: APIKey}, nil
}

// TestClientAuthenticatorAcceptsOnlyClientFormat 验证只按统一客户格式查询摘要。
func TestClientAuthenticatorAcceptsOnlyClientFormat(t *testing.T) {
	lookup := &tokenLookup{}
	authenticator := NewClientAuthenticator(lookup, [32]byte{1})
	if _, err := authenticator.Authenticate(t.Context(), "not-a-client-credential-with-enough-entropy"); err == nil {
		t.Fatal("格式有误的凭证不应通过认证")
	}
	if lookup.called {
		t.Fatal("格式有误的凭证不应查询仓储")
	}
	secret, err := authenticator.signer.Issue("client", time.Now().Add(time.Hour))
	if err != nil {
		t.Fatal(err)
	}
	expired, _ := authenticator.signer.Issue("client", time.Now().Add(-time.Hour))
	console, _ := NewJWT([32]byte{1}, ConsoleAudience).Issue("client", time.Now().Add(time.Hour))
	short := NewClientKey()
	for _, invalid := range []string{short + "x", short[:len(short)-1], short[:len(short)-1] + "!", secret + "x", expired, console, "pi_client_0123456789abcdefghijklmnopqrstuvwxyzABCDEFG"} {
		if _, err := authenticator.Authenticate(t.Context(), invalid); err == nil || lookup.called {
			t.Fatal("无效格式或签名不能查询仓储")
		}
	}
	for _, raw := range []string{short, secret} {
		identity, err := authenticator.Authenticate(t.Context(), raw)
		if err != nil {
			t.Fatal(err)
		}
		if identity.Kind != APIKey || lookup.digest != TokenDigest(raw) {
			t.Fatal("客户令牌没有按摘要解析为客户身份")
		}
	}
}
