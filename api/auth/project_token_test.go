package auth

import (
	"context"
	"testing"
)

// tokenLookup 记录认证是否访问仓储，避免旧格式凭证触发摘要查询。
type tokenLookup struct {
	called bool
	digest string
}

// ProjectIdentity 返回固定客户身份并记录收到的摘要。
func (l *tokenLookup) ProjectIdentity(_ context.Context, digest string) (Identity, error) {
	l.called = true
	l.digest = digest
	return Identity{Subject: "client", Kind: ProjectToken}, nil
}

// TestProjectAuthenticatorAcceptsOnlyClientFormat 验证旧格式不会自动获得统一客户能力。
func TestProjectAuthenticatorAcceptsOnlyClientFormat(t *testing.T) {
	lookup := &tokenLookup{}
	authenticator := NewProjectAuthenticator(lookup)
	if _, err := authenticator.Authenticate(t.Context(), "pi_legacy-credential-with-enough-entropy"); err == nil {
		t.Fatal("旧格式凭证不应通过认证")
	}
	if lookup.called {
		t.Fatal("旧格式凭证不应查询仓储")
	}
	secret := "pi_client_0123456789abcdefghijklmnopqrstuvwxyzABCDEFG"
	identity, err := authenticator.Authenticate(t.Context(), secret)
	if err != nil {
		t.Fatal(err)
	}
	if identity.Kind != ProjectToken || lookup.digest != TokenDigest(secret) {
		t.Fatal("新格式凭证没有按摘要解析为客户身份")
	}
}
