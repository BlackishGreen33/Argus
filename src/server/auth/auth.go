package auth

import (
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/url"
	"os"
	"regexp"
	"strings"
	"time"

	"argus/src/server/httpjson"
)

const (
	demoCookie            = "argus_demo_admin"
	demoCookieAge         = 8 * 60 * 60
	defaultAdminEmail     = "admin@argus.local"
	guestEmail            = "guest@argus.local"
	emailPasswordRequired = "请输入 Email 和密码"
	loginFailed           = "登录失败"
	authNotConfigured     = "Supabase Auth is not configured"
)

type Service struct {
	demo       bool
	adminEmail string
	google     bool
	github     bool
	authURL    string
	apiKey     string
	sessionKey string
	client     *http.Client
}

type authIdentity struct {
	Email    string `json:"email"`
	Role     string `json:"role"`
	Provider string `json:"provider,omitempty"`
}

func New() *Service {
	adminEmail, exists := os.LookupEnv("ADMIN_EMAIL")
	if !exists {
		adminEmail = defaultAdminEmail
	}
	a := &Service{
		demo:       os.Getenv("DEMO_MODE") == "true",
		adminEmail: strings.ToLower(adminEmail),
		google:     os.Getenv("AUTH_GOOGLE_ENABLED") == "true",
		github:     os.Getenv("AUTH_GITHUB_ENABLED") == "true",
		client: &http.Client{
			Timeout: 10 * time.Second,
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
	u, err := url.Parse(os.Getenv("NEXT_PUBLIC_SUPABASE_URL"))
	key := os.Getenv("NEXT_PUBLIC_SUPABASE_PUBLISHABLE_KEY")
	if err == nil && u.Hostname() != "" && (u.Scheme == "http" || u.Scheme == "https") &&
		u.User == nil && u.RawQuery == "" && u.Fragment == "" && key != "" && !strings.HasPrefix(key, "sb_secret_") {
		a.authURL = strings.TrimRight(u.String(), "/") + "/auth/v1"
		a.apiKey = key
		projectRef, _, _ := strings.Cut(strings.ToLower(u.Hostname()), ".")
		a.sessionKey = "sb-" + projectRef + "-auth-token"
	}
	return a
}

func (a *Service) Demo() bool {
	return a.demo
}

func (a *Service) AdminEmail() string {
	return a.adminEmail
}

// Next's in-process proxy retains the public Host when forwarding to Go.
// The scheme can change at the ingress, so only read its single forwarded value.
func Origin(r *http.Request) string {
	scheme := "http"
	forwarded := r.Header.Values("X-Forwarded-Proto")
	if r.TLS != nil || r.URL.Scheme == "https" || os.Getenv("VERCEL") == "1" ||
		(len(forwarded) == 1 && forwarded[0] == "https") {
		scheme = "https"
	}
	u, err := url.Parse(scheme + "://" + r.Host)
	if err != nil || u.Hostname() == "" || u.User != nil || u.Host != r.Host {
		return ""
	}
	host := strings.ToLower(r.Host)
	if (scheme == "https" && u.Port() == "443") || (scheme == "http" && u.Port() == "80") {
		host = strings.TrimSuffix(host, ":"+u.Port())
	}
	return scheme + "://" + host
}

func authSameOrigin(r *http.Request) bool {
	if origins := r.Header.Values("Origin"); len(origins) > 0 {
		expected := Origin(r)
		return len(origins) == 1 && expected != "" && strings.EqualFold(origins[0], expected)
	}
	return true
}

func (a *Service) Register(mux *http.ServeMux) {
	mux.HandleFunc("GET /api/auth/providers", func(w http.ResponseWriter, _ *http.Request) {
		authCacheHeaders(w)
		httpjson.Data(w, http.StatusOK, map[string]bool{"email": true, "google": a.google, "github": a.github})
	})
	mux.HandleFunc("GET /api/auth/me", func(w http.ResponseWriter, r *http.Request) {
		authCacheHeaders(w)
		httpjson.Data(w, http.StatusOK, a.resolveUser(w, r))
	})
	mux.HandleFunc("POST /api/auth/demo-login", a.demoLogin)
	mux.HandleFunc("POST /api/auth/login", a.login)
	mux.HandleFunc("GET /api/auth/oauth/{provider}", a.oauthURL)
	mux.HandleFunc("GET /api/auth/callback", a.oauthCallback)
	mux.HandleFunc("POST /api/auth/logout", a.logout)
}

func (a *Service) RequireAdmin(w http.ResponseWriter, r *http.Request) (string, bool) {
	if !authSameOrigin(r) {
		return "", false
	}
	user := a.resolveUser(w, r)
	if user.Role != "admin" {
		return "", false
	}
	return user.Email, true
}

func (a *Service) role(email string) string {
	if email != "" && strings.ToLower(email) == a.adminEmail {
		return "admin"
	}
	return "guest"
}

func (a *Service) resolveUser(w http.ResponseWriter, r *http.Request) authIdentity {
	guest := authIdentity{Email: guestEmail, Role: "guest"}
	if cookie, err := r.Cookie(demoCookie); a.demo && err == nil && cookie.Value == "1" {
		return authIdentity{Email: a.adminEmail, Role: "admin", Provider: "demo"}
	}
	if a.authURL == "" {
		return guest
	}
	session := a.readSession(r)
	if !session.valid() {
		return guest
	}
	var rotated []byte
	attemptedRefresh := session.nearExpiry()
	if attemptedRefresh {
		next, stored, failure := a.refresh(r.Context(), session)
		if failure == nil {
			session, rotated = next, stored
		} else if session.expired() {
			if failure.endsSession() {
				a.clearSession(w, r)
			}
			return guest
		}
	}
	email, failure := a.verifiedEmail(r.Context(), session.AccessToken)
	if failure != nil && failure.status == http.StatusUnauthorized && !failure.endsSession() && !attemptedRefresh {
		next, stored, refreshFailure := a.refresh(r.Context(), session)
		if refreshFailure == nil {
			rotated = stored
			email, failure = a.verifiedEmail(r.Context(), next.AccessToken)
		} else if refreshFailure.endsSession() {
			failure = refreshFailure
		}
	}
	if failure != nil && failure.endsSession() {
		a.clearSession(w, r)
	} else if rotated != nil {
		writeAuthStorage(w, r, a.sessionKey, rotated)
	}
	if failure != nil || email == "" {
		return guest
	}
	return authIdentity{Email: strings.ToLower(email), Role: a.role(email)}
}

func (a *Service) demoLogin(w http.ResponseWriter, r *http.Request) {
	authCacheHeaders(w)
	if !authSameOrigin(r) {
		httpjson.Error(w, http.StatusForbidden, loginFailed)
		return
	}
	if !a.demo {
		httpjson.Error(w, http.StatusForbidden, "Demo login is disabled")
		return
	}
	body := struct {
		Email    json.RawMessage `json:"email"`
		Provider any             `json:"provider"`
	}{}
	email, provider := a.adminEmail, any("email")
	if httpjson.Read(w, r, &body) {
		var provided string
		if json.Unmarshal(body.Email, &provided) == nil && strings.Contains(provided, "@") {
			email = strings.ToLower(provided)
		}
		if body.Provider != nil {
			provider = body.Provider
		}
	}
	setArgusCookie(w, r, demoCookie, "1", demoCookieAge)
	httpjson.Data(w, http.StatusOK, map[string]any{"email": email, "role": "admin", "provider": provider})
}

func (a *Service) login(w http.ResponseWriter, r *http.Request) {
	authCacheHeaders(w)
	if !authSameOrigin(r) {
		httpjson.Error(w, http.StatusForbidden, loginFailed)
		return
	}
	var body struct {
		Email    string `json:"email"`
		Password string `json:"password"`
	}
	if !httpjson.Read(w, r, &body) {
		httpjson.Error(w, http.StatusBadRequest, emailPasswordRequired)
		return
	}
	email := strings.ToLower(strings.TrimSpace(body.Email))
	if email == "" || body.Password == "" {
		httpjson.Error(w, http.StatusBadRequest, emailPasswordRequired)
		return
	}
	if a.demo {
		setArgusCookie(w, r, demoCookie, "1", demoCookieAge)
		httpjson.Data(w, http.StatusOK, authIdentity{Email: email, Role: "admin", Provider: "email"})
		return
	}
	if a.authURL == "" {
		httpjson.Error(w, http.StatusUnauthorized, authNotConfigured)
		return
	}
	session, stored, failure := a.token(r.Context(), "password", map[string]string{"email": email, "password": body.Password})
	if failure != nil {
		message := loginFailed
		if failure.status >= 400 && failure.status < 500 && failure.message != "" {
			message = failure.message
		}
		httpjson.Error(w, http.StatusUnauthorized, message)
		return
	}
	email, failure = a.verifiedEmail(r.Context(), session.AccessToken)
	if failure != nil || email == "" {
		httpjson.Error(w, http.StatusUnauthorized, loginFailed)
		return
	}
	a.clearVerifiers(w, r)
	writeAuthStorage(w, r, a.sessionKey, stored)
	httpjson.Data(w, http.StatusOK, authIdentity{Email: email, Role: a.role(email), Provider: "email"})
}

func (a *Service) oauthURL(w http.ResponseWriter, r *http.Request) {
	authCacheHeaders(w)
	provider := r.PathValue("provider")
	if provider != "google" && provider != "github" {
		httpjson.Error(w, http.StatusBadRequest, "不支持的登录 Provider")
		return
	}
	if (provider == "google" && !a.google) || (provider == "github" && !a.github) {
		httpjson.Error(w, http.StatusBadRequest, "该 Provider 尚未配置")
		return
	}
	if a.authURL == "" {
		httpjson.Error(w, http.StatusBadRequest, authNotConfigured)
		return
	}
	origin := Origin(r)
	if origin == "" {
		httpjson.Error(w, http.StatusBadRequest, "无法创建登录链接")
		return
	}
	var random [32]byte
	rand.Read(random[:])
	verifier := base64.RawURLEncoding.EncodeToString(random[:])
	challenge := sha256.Sum256([]byte(verifier))
	query := url.Values{
		"provider":              {provider},
		"redirect_to":           {origin + "/api/auth/callback"},
		"code_challenge":        {base64.RawURLEncoding.EncodeToString(challenge[:])},
		"code_challenge_method": {"s256"},
	}
	writeAuthStorage(w, r, a.sessionKey+"-code-verifier", []byte(`"`+verifier+`"`))
	httpjson.Data(w, http.StatusOK, map[string]string{"url": a.authURL + "/authorize?" + query.Encode()})
}

var pkceVerifierPattern = regexp.MustCompile(`^[A-Za-z0-9._~-]{43,128}$`)

func (a *Service) oauthCallback(w http.ResponseWriter, r *http.Request) {
	authCacheHeaders(w)
	location := "/?auth=error"
	code := r.URL.Query().Get("code")
	if a.authURL != "" && authSameOrigin(r) && code != "" {
		key := a.sessionKey + "-code-verifier"
		var storedVerifier string
		_ = json.Unmarshal(readAuthStorage(r, key), &storedVerifier)
		verifier, _, _ := strings.Cut(storedVerifier, "/")
		if pkceVerifierPattern.MatchString(verifier) {
			_, stored, failure := a.token(r.Context(), "pkce", map[string]string{"auth_code": code, "code_verifier": verifier})
			if failure == nil {
				writeAuthStorage(w, r, a.sessionKey, stored)
				location = "/"
			}
		}
		writeAuthStorage(w, r, key, nil)
	}
	w.Header().Set("Location", location)
	w.WriteHeader(http.StatusFound)
}

func (a *Service) logout(w http.ResponseWriter, r *http.Request) {
	authCacheHeaders(w)
	if !authSameOrigin(r) {
		httpjson.Error(w, http.StatusForbidden, loginFailed)
		return
	}
	setArgusCookie(w, r, demoCookie, "", -1)
	if a.authURL != "" {
		session := a.readSession(r)
		if session.valid() {
			if session.nearExpiry() {
				if next, _, failure := a.refresh(r.Context(), session); failure == nil {
					session = next
				}
			}
			a.authRequest(r.Context(), http.MethodPost, "/logout?scope=local", session.AccessToken, nil)
		}
		a.clearSession(w, r)
	}
	httpjson.Data(w, http.StatusOK, map[string]bool{"loggedOut": true})
}
