package backend

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type supabaseSession struct {
	AccessToken  string `json:"access_token"`
	RefreshToken string `json:"refresh_token"`
	ExpiresAt    int64  `json:"expires_at"`
	ExpiresIn    int64  `json:"expires_in"`
}

type authFailure struct {
	status  int
	code    string
	message string
}

func (s supabaseSession) valid() bool {
	return s.AccessToken != "" && s.RefreshToken != ""
}

func (s supabaseSession) nearExpiry() bool {
	return s.ExpiresAt > 0 && s.ExpiresAt <= time.Now().Unix()+90
}

func (s supabaseSession) expired() bool {
	return s.ExpiresAt > 0 && s.ExpiresAt <= time.Now().Unix()
}

func (e authFailure) endsSession() bool {
	switch e.code {
	case "session_not_found", "refresh_token_not_found", "session_expired", "user_not_found", "user_banned":
		return true
	}
	return false
}

func (a *authService) readSession(r *http.Request) supabaseSession {
	var session supabaseSession
	if json.Unmarshal(readAuthStorage(r, a.sessionKey), &session) != nil {
		return supabaseSession{}
	}
	return session
}

func (a *authService) refresh(ctx context.Context, session supabaseSession) (supabaseSession, []byte, *authFailure) {
	return a.token(ctx, "refresh_token", map[string]string{"refresh_token": session.RefreshToken})
}

func (a *authService) token(ctx context.Context, grant string, body map[string]string) (supabaseSession, []byte, *authFailure) {
	raw, failure := a.authRequest(ctx, http.MethodPost, "/token?grant_type="+grant, "", body)
	if failure != nil {
		return supabaseSession{}, nil, failure
	}
	var session supabaseSession
	if json.Unmarshal(raw, &session) != nil || !session.valid() {
		return supabaseSession{}, nil, &authFailure{}
	}
	if session.ExpiresAt == 0 {
		if session.ExpiresIn <= 0 {
			return supabaseSession{}, nil, &authFailure{}
		}
		session.ExpiresAt = time.Now().Unix() + session.ExpiresIn
		var fullSession map[string]json.RawMessage
		if json.Unmarshal(raw, &fullSession) != nil {
			return supabaseSession{}, nil, &authFailure{}
		}
		fullSession["expires_at"] = json.RawMessage(strconv.FormatInt(session.ExpiresAt, 10))
		var err error
		raw, err = json.Marshal(fullSession)
		if err != nil {
			return supabaseSession{}, nil, &authFailure{}
		}
	}
	return session, raw, nil
}

func (a *authService) verifiedEmail(ctx context.Context, accessToken string) (string, *authFailure) {
	raw, failure := a.authRequest(ctx, http.MethodGet, "/user", accessToken, nil)
	if failure != nil {
		return "", failure
	}
	var result struct {
		Email string `json:"email"`
		User  *struct {
			Email string `json:"email"`
		} `json:"user"`
	}
	if json.Unmarshal(raw, &result) != nil {
		return "", &authFailure{}
	}
	if result.User != nil {
		return result.User.Email, nil
	}
	return result.Email, nil
}

func (a *authService) authRequest(
	ctx context.Context, method, path, accessToken string, body map[string]string,
) ([]byte, *authFailure) {
	var input io.Reader
	if body != nil {
		encoded, err := json.Marshal(body)
		if err != nil {
			return nil, &authFailure{}
		}
		input = bytes.NewReader(encoded)
	}
	request, err := http.NewRequestWithContext(ctx, method, a.authURL+path, input)
	if err != nil {
		return nil, &authFailure{}
	}
	if body != nil {
		request.Header.Set("Content-Type", "application/json")
	}
	if accessToken == "" {
		accessToken = a.apiKey
	}
	request.Header.Set("apikey", a.apiKey)
	request.Header.Set("Authorization", "Bearer "+accessToken)
	request.Header.Set("X-Supabase-Api-Version", "2024-01-01")
	res, err := a.client.Do(request)
	if err != nil {
		return nil, &authFailure{}
	}
	defer res.Body.Close()
	const maxAuthResponse = 1 << 20
	raw, err := io.ReadAll(io.LimitReader(res.Body, maxAuthResponse+1))
	if err != nil || len(raw) > maxAuthResponse {
		return nil, &authFailure{status: res.StatusCode}
	}
	if res.StatusCode >= 200 && res.StatusCode < 300 {
		return raw, nil
	}
	failure := &authFailure{status: res.StatusCode}
	var fields map[string]json.RawMessage
	if json.Unmarshal(raw, &fields) == nil {
		failure.code = firstAuthField(fields, "code", "error_code")
		failure.message = firstAuthField(fields, "msg", "message", "error_description", "error")
	}
	return nil, failure
}

func firstAuthField(fields map[string]json.RawMessage, names ...string) string {
	for _, name := range names {
		var value string
		if json.Unmarshal(fields[name], &value) == nil && value != "" {
			return value
		}
	}
	return ""
}

const (
	authMaxAge       = 400 * 24 * 60 * 60
	authChunkSize    = 3180
	authBase64Prefix = "base64-"
)

func authCacheHeaders(w http.ResponseWriter) {
	w.Header().Set("Cache-Control", "private, no-cache, no-store, must-revalidate, max-age=0")
	w.Header().Set("Expires", "0")
	w.Header().Set("Pragma", "no-cache")
}

func setArgusCookie(w http.ResponseWriter, r *http.Request, name, value string, age int) {
	http.SetCookie(w, &http.Cookie{
		Name: name, Value: value, Path: "/", MaxAge: age, SameSite: http.SameSiteLaxMode,
		HttpOnly: true, Secure: strings.HasPrefix(effectiveOrigin(r), "https://"),
	})
}

// Supabase SSR keeps the original storage key when it fits in one cookie.
// Larger values use numbered chunks of the same encoded string.
func readAuthStorage(r *http.Request, key string) []byte {
	byName := make(map[string]string)
	for _, cookie := range r.Cookies() {
		if _, exists := byName[cookie.Name]; !exists && authStorageName(cookie.Name, key) {
			value, err := url.PathUnescape(cookie.Value)
			if err != nil {
				value = cookie.Value
			}
			byName[cookie.Name] = value
		}
	}
	value := byName[key]
	if value == "" {
		var joined strings.Builder
		for number := 0; ; number++ {
			chunk := byName[key+"."+strconv.Itoa(number)]
			if chunk == "" {
				break
			}
			joined.WriteString(chunk)
		}
		value = joined.String()
	}
	if !strings.HasPrefix(value, authBase64Prefix) {
		return []byte(value)
	}
	decoded, err := base64.RawURLEncoding.DecodeString(strings.TrimRight(value[len(authBase64Prefix):], "="))
	if err != nil {
		return nil
	}
	return decoded
}

var authChunkNumber = regexp.MustCompile(`^(0|[1-9][0-9]*)$`)
var authFlowCookie = regexp.MustCompile(`^-flow-[A-Za-z0-9_-]{8,64}-code-verifier(?:\.(?:0|[1-9][0-9]*))?$`)

func authStorageName(name, key string) bool {
	if name == key {
		return true
	}
	suffix, matches := strings.CutPrefix(name, key+".")
	return matches && authChunkNumber.MatchString(suffix)
}

func writeAuthStorage(w http.ResponseWriter, r *http.Request, key string, raw []byte) {
	current := make(map[string]string)
	for _, cookie := range r.Cookies() {
		if authStorageName(cookie.Name, key) {
			current[cookie.Name] = cookie.Value
		}
	}
	next := make(map[string]string)
	if raw != nil {
		encoded := authBase64Prefix + base64.RawURLEncoding.EncodeToString(raw)
		if len(encoded) <= authChunkSize {
			next[key] = encoded
		} else {
			for offset, index := 0, 0; offset < len(encoded); offset, index = offset+authChunkSize, index+1 {
				next[key+"."+strconv.Itoa(index)] = encoded[offset:min(offset+authChunkSize, len(encoded))]
			}
		}
	}
	authCacheHeaders(w)
	for name := range current {
		if _, keep := next[name]; !keep {
			setArgusCookie(w, r, name, "", -1)
		}
	}
	for name, value := range next {
		if current[name] != value {
			setArgusCookie(w, r, name, value, authMaxAge)
		}
	}
}

func (a *authService) clearVerifiers(w http.ResponseWriter, r *http.Request) {
	for _, cookie := range r.Cookies() {
		if authStorageName(cookie.Name, a.sessionKey+"-code-verifier") ||
			authStorageName(cookie.Name, a.sessionKey+"-flows-code-verifier") ||
			(strings.HasPrefix(cookie.Name, a.sessionKey) && authFlowCookie.MatchString(cookie.Name[len(a.sessionKey):])) {
			setArgusCookie(w, r, cookie.Name, "", -1)
		}
	}
}

func (a *authService) clearSession(w http.ResponseWriter, r *http.Request) {
	writeAuthStorage(w, r, a.sessionKey, nil)
	writeAuthStorage(w, r, a.sessionKey+"-user", nil)
	a.clearVerifiers(w, r)
}
