// 本文件从请求凭证解析身份，控制台写入先检查原点。
package router

import (
	"errors"
	"net"
	"net/http"
	"net/url"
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

// consoleOrigin 在所有写操作读取凭证或业务数据之前拒绝跨原点请求。
func consoleOrigin(origin string, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if !allowedConsoleOrigin(r, origin) {
				handler.Error(w, domain.Problem("FORBIDDEN", "", "无法确认请求来自当前控制台，请从应用地址重新打开页面并重试。"))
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

// allowedConsoleOrigin 检查浏览器的同源信号和 Next.js 以原始 Host 覆写的转发主机。
// 缺少浏览器信号时只允许已配置的精确原点，不能仅靠客户端转发头扩展授权。
func allowedConsoleOrigin(r *http.Request, configured string) bool {
	origins := r.Header.Values("Origin")
	sites := r.Header.Values("Sec-Fetch-Site")
	hosts := r.Header.Values("X-Forwarded-Host")
	if configured == "" || len(origins) != 1 || len(hosts) > 1 || len(sites) > 1 {
		return false
	}
	if len(sites) == 1 && sites[0] != "same-origin" {
		return false
	}
	origin, err := url.Parse(origins[0])
	if err != nil || origin.Hostname() == "" || origin.User != nil || strings.Contains(origin.Host, ",") {
		return false
	}
	if origins[0] != origin.Scheme+"://"+origin.Host {
		return false
	}
	if len(hosts) == 1 && !strings.EqualFold(origin.Host, hosts[0]) {
		return false
	}
	if origins[0] == configured {
		return true
	}
	dynamic := configured == "same-origin" || strings.HasPrefix(configured, "http://")
	if !dynamic || len(sites) != 1 || len(hosts) != 1 {
		return false
	}
	if origin.Scheme == "https" {
		return true
	}
	// 本地 HTTP 只能使用同一监听端口，不能把其他本地应用当作控制台。
	local, err := url.Parse(configured)
	if err != nil || local.Scheme != "http" || origin.Scheme != "http" || local.Port() != origin.Port() {
		return false
	}
	return origin.Hostname() == "localhost" || net.ParseIP(origin.Hostname()).IsLoopback()
}

// deviceIdentity 校验单条录制凭证，不使用浏览器会话或客户服务令牌。
func deviceIdentity(lookup auth.DeviceLookup, next http.HandlerFunc) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		actor, err := auth.AuthenticateDevice(r.Context(), lookup, bearerToken(r))
		if err != nil {
			var problem *domain.Error
			if errors.As(err, &problem) && problem.Code == "UNAUTHENTICATED" {
				w.Header().Set("WWW-Authenticate", "Bearer")
			}
			handler.Error(w, err)
			return
		}
		handler.RecordActor(w, actor)
		next(w, r.WithContext(auth.WithIdentity(r.Context(), actor)))
	})
}
