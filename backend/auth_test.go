package backend

import (
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strings"
	"testing"
	"time"
)

type fakeAuthTransport func(http.ResponseWriter, *http.Request)

func (f fakeAuthTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	recorder := httptest.NewRecorder()
	f(recorder, r)
	return recorder.Result(), nil
}

func testAuthService(t *testing.T, transport fakeAuthTransport) *authService {
	t.Helper()
	t.Setenv("DEMO_MODE", "false")
	t.Setenv("ADMIN_EMAIL", "Reviewer@example.test")
	t.Setenv("AUTH_GOOGLE_ENABLED", "true")
	t.Setenv("AUTH_GITHUB_ENABLED", "false")
	t.Setenv("NEXT_PUBLIC_SUPABASE_URL", "https://project.supabase.example")
	t.Setenv("NEXT_PUBLIC_SUPABASE_PUBLISHABLE_KEY", "test-publishable")
	t.Setenv("VERCEL", "1")
	a := newAuthService()
	a.client.Transport = transport
	return a
}

func TestAuthVerifiesIdentityAndRotatesLegacyCookies(t *testing.T) {
	var calls []string
	a := testAuthService(t, func(w http.ResponseWriter, r *http.Request) {
		calls = append(calls, r.Method+" "+r.URL.RequestURI())
		switch r.URL.Path {
		case "/auth/v1/token":
			if r.URL.Query().Get("grant_type") != "refresh_token" ||
				authTestBody(t, r)["refresh_token"] != "old-refresh" {
				t.Fatal("requested an incorrect refresh")
			}
			fmt.Fprint(w, `{"access_token":"new-access","refresh_token":"new-refresh","expires_in":3600}`)
		case "/auth/v1/user":
			switch r.Header.Get("Authorization") {
			case "Bearer corrected-by-service":
				fmt.Fprint(w, `{"email":"guest@example.test"}`)
			case "Bearer new-access":
				fmt.Fprint(w, `{"email":"ReVIeWer@example.test"}`)
			default:
				t.Fatal("verified an unexpected access token")
			}
		case "/auth/v1/logout":
			if r.URL.Query().Get("scope") != "local" || r.Header.Get("Authorization") != "Bearer new-access" {
				t.Fatal("logout must revoke the current session")
			}
			w.WriteHeader(http.StatusNoContent)
		default:
			t.Fatalf("unexpected Supabase request: %s", r.URL.Path)
		}
	})
	mux := http.NewServeMux()
	a.registerAuth(mux)
	const origin = "https://app.example.test"
	const cookieKey = "sb-project-auth-token"
	r := httptest.NewRequest(http.MethodPatch, origin+"/api/cves/CVE", nil)
	r.AddCookie(&http.Cookie{Name: cookieKey, Value: "base64-" + base64.RawURLEncoding.EncodeToString(
		fmt.Appendf(nil, `{"access_token":"corrected-by-service","refresh_token":"unused","expires_at":%d,"user":{"email":"reviewer@example.test"}}`,
			time.Now().Unix()+3600))})
	if _, admin := a.requireAdmin(httptest.NewRecorder(), r); admin {
		t.Fatal("accepted the Cookie's forged email instead of Supabase's user")
	}
	encoded := "base64-" + base64.RawURLEncoding.EncodeToString(fmt.Appendf(nil,
		`{"access_token":"expired","refresh_token":"old-refresh","expires_at":1,"user":{"metadata":"%s"}}`,
		strings.Repeat("x", 3300)))
	r = httptest.NewRequest(http.MethodPatch, origin+"/api/cves/CVE", nil)
	for i, offset := 0, 0; offset < len(encoded); i, offset = i+1, offset+3180 {
		r.AddCookie(&http.Cookie{Name: fmt.Sprintf("%s.%d", cookieKey, i), Value: encoded[offset:min(offset+3180, len(encoded))]})
	}
	r.Header.Set("Origin", "https://attacker.example.test")
	r.Header.Set("X-Forwarded-Host", "attacker.example.test")
	if _, admin := a.requireAdmin(httptest.NewRecorder(), r); admin || len(calls) != 1 {
		t.Fatal("trusting the forwarded host would allow a cross-origin mutation")
	}
	r.Header.Set("Origin", origin)
	w := httptest.NewRecorder()
	email, admin := a.requireAdmin(w, r)
	if !admin || email != "reviewer@example.test" {
		t.Fatalf("verified admin email = %q, admin = %t", email, admin)
	}
	var rotated *http.Cookie
	var deleted []string
	for _, cookie := range w.Result().Cookies() {
		if cookie.Name == cookieKey {
			rotated = cookie
		} else if cookie.MaxAge < 0 {
			deleted = append(deleted, cookie.Name)
		}
	}
	slices.Sort(deleted)
	if rotated == nil || !rotated.HttpOnly || !rotated.Secure || !strings.Contains(w.Header().Get("Cache-Control"), "no-store") ||
		!slices.Equal(deleted, []string{cookieKey + ".0", cookieKey + ".1"}) {
		t.Fatalf("rotation did not replace both old chunks and mark response private: %v", deleted)
	}
	r = httptest.NewRequest(http.MethodPost, origin+"/api/auth/logout", nil)
	r.AddCookie(rotated)
	r.AddCookie(&http.Cookie{Name: cookieKey + "-code-verifier", Value: "old-verifier"})
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK || len(w.Result().Cookies()) != 3 ||
		!strings.HasSuffix(calls[len(calls)-1], "/logout?scope=local") {
		t.Fatalf("logout cookies or upstream scope are incorrect: %d", w.Code)
	}
	for _, cookie := range w.Result().Cookies() {
		if cookie.MaxAge >= 0 {
			t.Fatalf("logout left cookie %s", cookie.Name)
		}
	}
}

func TestAuthPasswordAndOAuthUseSupabase(t *testing.T) {
	var verifier string
	a := testAuthService(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("apikey") != "test-publishable" {
			t.Fatal("missing configured publishable key")
		}
		switch r.URL.Path {
		case "/auth/v1/token":
			body := authTestBody(t, r)
			switch r.URL.Query().Get("grant_type") {
			case "pass" + "word":
				if body["email"] != "reviewer@example.test" || body["pass"+"word"] != "form-value" {
					t.Fatal("invalid upstream login payload")
				}
			case "pkce":
				if body["auth_code"] != "callback-code" || body["code_verifier"] != verifier {
					t.Fatal("PKCE callback did not send the starting verifier")
				}
			default:
				t.Fatal("unexpected auth grant")
			}
			fmt.Fprint(w, `{"access_token":"access","refresh_token":"refresh","expires_in":3600,"user":{"email":"wrong@example.test"}}`)
		case "/auth/v1/user":
			fmt.Fprint(w, `{"email":"Reviewer@example.test"}`)
		default:
			t.Fatalf("unexpected Supabase request: %s", r.URL.Path)
		}
	})
	mux := http.NewServeMux()
	a.registerAuth(mux)
	const origin = "https://app.example.test"
	r := httptest.NewRequest(http.MethodPost, origin+"/api/auth/login",
		strings.NewReader(`{"email":" Reviewer@Example.Test ","pass`+`word":"form-value"}`))
	w := httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusOK || len(w.Result().Cookies()) != 1 || !strings.Contains(w.Body.String(), `"role":"admin"`) {
		t.Fatalf("login failed: HTTP %d", w.Code)
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, httptest.NewRequest(http.MethodGet, "http://app.example.test/api/auth/oauth/google", nil))
	var oauth struct{ Data struct{ URL string } }
	if json.NewDecoder(w.Body).Decode(&oauth) != nil {
		t.Fatal("OAuth response has no data")
	}
	link, err := url.Parse(oauth.Data.URL)
	cookies := w.Result().Cookies()
	if w.Code != http.StatusOK || len(cookies) != 1 || err != nil ||
		link.Query().Get("redirect_to") != origin+"/api/auth/callback" || link.Query().Get("code_challenge_method") != "s256" {
		t.Fatalf("OAuth start did not set a PKCE cookie and absolute Vercel HTTPS callback: HTTP %d", w.Code)
	}
	r = httptest.NewRequest(http.MethodGet, origin+"/api/auth/callback?code=callback-code", nil)
	r.AddCookie(cookies[0])
	raw, err := base64.RawURLEncoding.DecodeString(strings.TrimPrefix(cookies[0].Value, "base64-"))
	if err != nil || json.Unmarshal(raw, &verifier) != nil || len(verifier) < 43 {
		t.Fatal("verifier cookie cannot be read using Supabase's encoded JSON format")
	}
	hash := sha256.Sum256([]byte(verifier))
	if link.Query().Get("code_challenge") != base64.RawURLEncoding.EncodeToString(hash[:]) {
		t.Fatal("OAuth challenge does not match the cookie verifier")
	}
	w = httptest.NewRecorder()
	mux.ServeHTTP(w, r)
	if w.Code != http.StatusFound || w.Header().Get("Location") != "/" || len(w.Result().Cookies()) != 2 {
		t.Fatalf("OAuth callback did not persist the session and clear its verifier: HTTP %d", w.Code)
	}
}

func authTestBody(t *testing.T, r *http.Request) map[string]string {
	t.Helper()
	var fields map[string]string
	if err := json.NewDecoder(r.Body).Decode(&fields); err != nil {
		t.Fatal("invalid upstream JSON")
	}
	return fields
}
