package gateway

import (
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"regexp"
	"strings"
	"testing"

	"github.com/guohai163/openai-gateway/web"
)

const testAdminPathPrefix = "0123456789abcdef0123456789abcdef"
const testAdminAPIPath = "/" + testAdminPathPrefix + adminAPIPath

func TestAdminPathConfiguration(t *testing.T) {
	t.Setenv("DATABASE_URL", "postgresql://local/test")
	t.Setenv("MASTER_KEY", "AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA=")
	for _, prefix := range []string{"", testAdminPathPrefix, strings.Repeat("A_-0", 8), strings.Repeat("a", 31), strings.Repeat("a", 33), "/" + testAdminPathPrefix[1:], " " + testAdminPathPrefix} {
		t.Setenv("ADMIN_PATH_PREFIX", prefix)
		c, err := LoadConfig()
		valid := prefix == "" || prefix == testAdminPathPrefix || prefix == strings.Repeat("A_-0", 8)
		if valid && (err != nil || c.AdminPathPrefix != prefix) || !valid && (err == nil || !strings.Contains(err.Error(), "ADMIN_PATH_PREFIX")) {
			t.Fatalf("unexpected configuration for %q: %v", prefix, err)
		}
	}
}

func TestAdminPathOnlyServesConsoleUnderConfiguredPrefix(t *testing.T) {
	const base = "/" + testAdminPathPrefix + "/"
	a := &App{Config: Config{AdminPathPrefix: testAdminPathPrefix}, loginAttempts: map[string]loginLimit{}}
	check := func(h http.Handler, method, path string, want int) *httptest.ResponseRecorder {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest(method, path, nil))
		if w.Code != want {
			t.Fatalf("%s %s = %d, want %d", method, path, w.Code, want)
		}
		return w
	}
	h := a.Handler(web.Assets())
	for _, path := range []string{"/", "/index.html", "/theme-init.js", "/openai-icon.png", "/" + strings.Repeat("b", 32) + "/"} {
		w := check(h, http.MethodGet, path, http.StatusNotFound)
		if strings.Contains(w.Body.String()+w.Header().Get("Location"), testAdminPathPrefix) {
			t.Fatalf("GET %s revealed the console prefix", path)
		}
	}
	for _, endpoint := range []string{"login", "mfa", "backups"} {
		check(h, http.MethodPost, adminAPIPath+"/"+endpoint, http.StatusNotFound)
	}
	check(h, http.MethodPost, testAdminAPIPath+"/login", http.StatusBadRequest)
	check(h, http.MethodPost, testAdminAPIPath+"/mfa", http.StatusUnauthorized)
	check(h, http.MethodGet, testAdminAPIPath+"/logs/stream", http.StatusUnauthorized)

	w := check(h, http.MethodGet, base, http.StatusOK)
	if !strings.Contains(w.Body.String(), `id="root"`) || w.Header().Get("Referrer-Policy") != "no-referrer" || w.Header().Get("Cache-Control") != "no-store" {
		t.Fatal("console HTML or its response headers are incorrect")
	}
	page, err := url.Parse(base)
	if err != nil {
		t.Fatal(err)
	}
	assets := regexp.MustCompile(`(?:href|src)="([^"]+)"`).FindAllStringSubmatch(w.Body.String(), -1)
	if len(assets) < 4 {
		t.Fatal("missing console assets")
	}
	for _, asset := range assets {
		ref, err := page.Parse(asset[1])
		if err != nil || !strings.HasPrefix(ref.Path, base) {
			t.Fatalf("console asset is outside the prefix: %s", asset[1])
		}
		check(h, http.MethodGet, ref.Path, http.StatusOK)
		check(h, http.MethodGet, strings.TrimPrefix(ref.Path, strings.TrimSuffix(base, "/")), http.StatusNotFound)
	}

	disabled := (&App{}).Handler(web.Assets())
	check(disabled, http.MethodGet, base, http.StatusNotFound)
	check(disabled, http.MethodPost, testAdminAPIPath+"/login", http.StatusNotFound)
}

func TestModelAPIKeyWorksAcrossHostnames(t *testing.T) {
	a, srv := testApp(t)
	seed(t, a)
	for _, host := range []string{"api.a.com", "api.b.com"} {
		r, err := http.NewRequest(http.MethodGet, srv.URL+"/v1/models", nil)
		if err != nil {
			t.Fatal(err)
		}
		r.Host = host
		r.Header.Set("Authorization", "Bearer openai-g1")
		res, err := srv.Client().Do(r)
		if err != nil {
			t.Fatal(err)
		}
		body, err := io.ReadAll(res.Body)
		res.Body.Close()
		if err != nil || res.StatusCode != http.StatusOK || !strings.Contains(string(body), `"test-model"`) {
			t.Fatalf("%s returned %d: %s (%v)", host, res.StatusCode, body, err)
		}
	}
}
