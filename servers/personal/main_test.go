package main

import (
	"golang.org/x/crypto/bcrypt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"testing/fstest"
)

func TestCombinedRouting(t *testing.T) {
	cfg, err := loadConfigJSON(configJSON, "testing")
	if err != nil {
		t.Fatal(err)
	}
	cfg.ExpenseConfig.YNABToken = "test-token"
	hash, err := bcrypt.GenerateFromPassword([]byte("test-password"), bcrypt.MinCost)
	if err != nil {
		t.Fatal(err)
	}
	cfg.ExpensePasswordHash = string(hash)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "assets"), 0755); err != nil {
		t.Fatal(err)
	}
	for name, content := range map[string]string{"index.html": "Andrey", "assets/styles.css": "body {}"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte(content), 0644); err != nil {
			t.Fatal(err)
		}
	}
	cfg.StaticSites = map[string]string{"tarantsov.com": root}
	h, hosts, err := newHandler(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if !slices.Contains(hosts, "www.tarantsov.com") {
		t.Fatal("www missing from ACME hosts")
	}
	for _, handler := range []http.Handler{h, httpsRedirect(hosts, cfg.Redirects)} {
		w := httptest.NewRecorder()
		handler.ServeHTTP(w, httptest.NewRequest("GET", "https://www.tarantsov.com/a%2Fb/?q=x%20y", nil))
		if w.Code != 308 || w.Header().Get("Location") != "https://tarantsov.com/a%2Fb/?q=x%20y" {
			t.Fatal(w.Code, w.Header())
		}
	}
	for _, tc := range []struct {
		host, path, auth string
		code             int
		contains         string
	}{
		{"tarantsov.com", "/", "", 200, "Andrey"},
		{"TARANTSOV.COM:8080", "/", "", 200, "Andrey"},
		{"tarantsov.com", "/assets/styles.css", "", 200, ""},
		{"tarantsov.com", "/assets/", "", 404, ""},
		{"unknown.example", "/", "", 404, ""},
		{cfg.ExpenseHost, "/", "", 401, ""},
		{cfg.ExpenseHost, "/enter", "wrong", 401, ""},
		{cfg.ExpenseHost, "/?mock=simple", "test-password", 200, cfg.ExpenseConfig.PageTitle},
	} {
		t.Run(tc.host+tc.path+tc.auth, func(t *testing.T) {
			r := httptest.NewRequest("GET", "http://"+tc.host+tc.path, nil)
			if tc.auth != "" {
				r.SetBasicAuth(cfg.ExpenseUsername, tc.auth)
			}
			w := httptest.NewRecorder()
			h.ServeHTTP(w, r)
			if w.Code != tc.code {
				t.Fatalf("status %d, want %d", w.Code, tc.code)
			}
			if !strings.Contains(w.Body.String(), tc.contains) {
				t.Fatalf("missing expected content %q", tc.contains)
			}
		})
	}
}

func TestStaticPrivacyAndRedirects(t *testing.T) {
	h := staticHandler(fstest.MapFS{"index.html": {Data: []byte("home")}, "nested/index.html": {Data: []byte("nested")}, ".secret": {Data: []byte("hidden")}})
	for _, tc := range []struct {
		path string
		code int
	}{{"/.secret", 404}, {"/nested", 301}, {"/nested/", 200}, {"/missing", 404}} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", tc.path, nil))
		if w.Code != tc.code {
			t.Errorf("%s: %d", tc.path, w.Code)
		}
	}
}

func TestHTTPSRedirect(t *testing.T) {
	h := httpsRedirect([]string{"tarantsov.com"}, nil)
	for _, host := range []string{"tarantsov.com:80", "evil.example"} {
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("POST", "http://"+host+"/a?q=b", nil))
		if host == "evil.example" {
			if w.Code != 404 {
				t.Fatal(w.Code)
			}
		} else if w.Code != http.StatusPermanentRedirect || w.Header().Get("Location") != "https://tarantsov.com/a?q=b" {
			t.Fatal(w.Code, w.Header())
		}
	}
}

func TestDiskSiteFollowsDeploymentSymlink(t *testing.T) {
	root := t.TempDir()
	for _, version := range []string{"first", "second"} {
		dir := filepath.Join(root, version)
		if err := os.Mkdir(dir, 0755); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "index.html"), []byte(version), 0644); err != nil {
			t.Fatal(err)
		}
	}
	current := filepath.Join(root, "current")
	if err := os.Symlink(filepath.Join(root, "first"), current); err != nil {
		t.Fatal(err)
	}
	h := staticHandler(os.DirFS(current))
	check := func(want string) {
		t.Helper()
		w := httptest.NewRecorder()
		h.ServeHTTP(w, httptest.NewRequest("GET", "/", nil))
		if w.Code != 200 || w.Body.String() != want {
			t.Fatalf("got %d %q", w.Code, w.Body.String())
		}
	}
	check("first")
	upcoming := filepath.Join(root, "upcoming")
	if err := os.Symlink(filepath.Join(root, "second"), upcoming); err != nil {
		t.Fatal(err)
	}
	if err := os.Rename(upcoming, current); err != nil {
		t.Fatal(err)
	}
	check("second")
}
