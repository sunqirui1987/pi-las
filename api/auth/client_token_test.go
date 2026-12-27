package auth

import (
	"context"
	"testing"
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
	return Identity{Subject: "client", Kind: ClientToken}, nil
}

// TestClientAuthenticatorAcceptsOnlyClientFormat 验证只按统一客户格式查询摘要。
func TestClientAuthenticatorAcceptsOnlyClientFormat(t *testing.T) {
	lookup := &tokenLookup{}
	authenticator := NewClientAuthenticator(lookup)
	if _, err := authenticator.Authenticate(t.Context(), "not-a-client-credential-with-enough-entropy"); err == nil {
		t.Fatal("格式有误的凭证不应通过认证")
	}
	if lookup.called {
		t.Fatal("格式有误的凭证不应查询仓储")
	}
	secret := "pi_client_0123456789abcdefghijklmnopqrstuvwxyzABCDEFG"
	identity, err := authenticator.Authenticate(t.Context(), secret)
	if err != nil {
		t.Fatal(err)
	}
	if identity.Kind != ClientToken || lookup.digest != TokenDigest(secret) {
		t.Fatal("客户令牌没有按摘要解析为客户身份")
	}
}
