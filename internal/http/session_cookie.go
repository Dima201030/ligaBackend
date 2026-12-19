package httpapi

import (
	"net"
	"net/http"
	"strings"

	"github.com/Dima201030/ligaBackend/internal/auth"
)

const otlaSessionCookieName = "mpl_session"

func requestHost(r *http.Request) string {
	host := strings.TrimSpace(r.Header.Get("X-Forwarded-Host"))
	if host == "" {
		host = r.Host
	}
	if host == "" {
		return ""
	}
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.TrimSpace(host))
}

func isOtlaFamilyHost(host string) bool {
	return host == "otla.space" || strings.HasSuffix(host, ".otla.space")
}

func (s *Server) sessionCookieNameFor(r *http.Request) string {
	if r != nil && isOtlaFamilyHost(requestHost(r)) {
		return otlaSessionCookieName
	}
	return s.cfg.SessionCookieName()
}

func (s *Server) sessionCookieDomain(r *http.Request) string {
	if r != nil && isOtlaFamilyHost(requestHost(r)) {
		return "otla.space"
	}
	return ""
}

func (s *Server) readSessionCookie(r *http.Request) string {
	if r == nil {
		return ""
	}
	for _, name := range []string{s.sessionCookieNameFor(r), s.cfg.SessionCookieName(), otlaSessionCookieName, "__Host-mpl_session", "mpl_session"} {
		cookie, err := r.Cookie(name)
		if err == nil && strings.TrimSpace(cookie.Value) != "" {
			return cookie.Value
		}
	}
	return ""
}

func (s *Server) setSessionCookie(w http.ResponseWriter, r *http.Request, token string) {
	http.SetCookie(w, &http.Cookie{
		Name:     s.sessionCookieNameFor(r),
		Value:    token,
		Path:     "/",
		Domain:   s.sessionCookieDomain(r),
		HttpOnly: true,
		Secure:   s.cfg.CookieSecure,
		SameSite: http.SameSiteLaxMode,
		MaxAge:   int(auth.SessionAbsoluteTTL.Seconds()),
	})
}

func (s *Server) clearSessionCookie(w http.ResponseWriter, r *http.Request) {
	names := []string{s.sessionCookieNameFor(r), s.cfg.SessionCookieName(), otlaSessionCookieName}
	seen := map[string]bool{}
	for _, name := range names {
		if name == "" || seen[name] {
			continue
		}
		seen[name] = true
		http.SetCookie(w, &http.Cookie{
			Name:     name,
			Value:    "",
			Path:     "/",
			Domain:   s.sessionCookieDomain(r),
			HttpOnly: true,
			Secure:   s.cfg.CookieSecure,
			SameSite: http.SameSiteLaxMode,
			MaxAge:   -1,
		})
	}
}
