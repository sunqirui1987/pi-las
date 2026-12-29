// 本文件从请求凭证解析身份，控制台写入先检查原点。
package router

import (
	"errors"
	"net/http"
	"strings"

	"github.com/sunqirui1987/pi-las/api/auth"
	"github.com/sunqirui1987/pi-las/api/domain"
	"github.com/sunqirui1987/pi-las/api/handler"
	"github.com/sunqirui1987/pi-las/api/service/account"
)

// clientIdentity 只从唯一 Authorization 请求头绑定客户令牌身份。
func clientIdentity(authenticator *auth.ClientAuthenticator, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		identity, err := authenticator.Authenticate(r.Context(), bearerToken(r))
		if err != nil {
			var problem *domain.Error
			if errors.As(err, &problem) && problem.Code == "UNAUTHENTICATED" {
				w.Header().Set("WWW-Authenticate", "Bearer")
			}
			handler.Error(w, err)
			return
		}
		handler.RecordActor(w, identity)
		next(w, r.WithContext(auth.WithIdentity(r.Context(), identity)))
	})
}

// consoleIdentity 先认证操作人，再检查平台权限并绑定共享范围。
func consoleIdentity(accounts *handler.AccountHandler, platform bool, next http.HandlerFunc) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		profile, err := accounts.ResolveSession(r)
		if err != nil {
			handler.Error(w, err)
			return
		}
		identity := account.WorkspaceIdentity(profile)
		handler.RecordActor(w, identity)
		ctx := auth.WithIdentity(r.Context(), identity)
		if platform {
			if _, err := auth.RequireAdmin(ctx); err != nil {
				handler.Error(w, err)
				return
			}
		}
		next(w, r.WithContext(ctx))
	}
}

// consoleOrigin 为所有非只读控制台请求要求唯一且精确匹配的 Origin。
func consoleOrigin(origin string, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			origins := r.Header.Values("Origin")
			if origin == "" || len(origins) != 1 || origins[0] != origin {
				handler.Error(w, domain.Problem("FORBIDDEN", "", "请求不来自授权的控制台原点"))
				return
			}
		}
		next(w, r)
	})
}

// bearerToken 拒绝重复或格式无效的客户凭证头。
func bearerToken(r *http.Request) string {
	values := r.Header.Values("Authorization")
	if len(values) != 1 {
		return ""
	}
	parts := strings.Fields(values[0])
	if len(parts) != 2 || !strings.EqualFold(parts[0], "Bearer") {
		return ""
	}
	return parts[1]
}
