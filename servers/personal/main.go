package main

import (
	"context"
	"crypto/sha256"
	"crypto/subtle"
	"errors"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"path"
	"strings"
	"syscall"
	"time"

	"github.com/andreyvit/ynabexpenseform"
	"golang.org/x/crypto/acme"
	"golang.org/x/crypto/acme/autocert"
	"golang.org/x/crypto/bcrypt"
)

func main() {
	if err := run(); err != nil {
		log.Fatal(err)
	}
}

func run() error {
	env := flag.String("env", "development", "configuration environment")
	encrypt := flag.String("encrypt-secret", "", "encrypt stdin with the named key")
	flag.Parse()
	cfg, err := loadConfig(*env)
	if err != nil {
		return err
	}
	keys, err := loadKeyring(cfg.SecretKeyringPath)
	if err != nil {
		return err
	}
	if *encrypt != "" {
		data, err := io.ReadAll(io.LimitReader(os.Stdin, 1024*1024))
		if err != nil {
			return err
		}
		encrypted, err := encryptSecret(keys, *encrypt, strings.TrimSpace(string(data)))
		if err != nil {
			return err
		}
		fmt.Println(encrypted)
		return nil
	}
	cfg.ExpenseConfig.YNABToken, err = decryptSecret(keys, cfg.ExpenseConfig.YNABToken)
	if err != nil {
		return fmt.Errorf("YNAB token: %w", err)
	}
	cfg.ExpensePasswordHash, err = decryptSecret(keys, cfg.ExpensePasswordHash)
	if err != nil {
		return fmt.Errorf("expense password hash: %w", err)
	}
	handler, hosts, err := newHandler(cfg)
	if err != nil {
		return err
	}
	return serve(cfg, handler, hosts)
}

func hostname(host string) string {
	if h, _, err := net.SplitHostPort(host); err == nil {
		host = h
	}
	return strings.ToLower(strings.TrimSuffix(host, "."))
}

func newHandler(cfg Config) (http.Handler, []string, error) {
	routes := make(map[string]http.Handler)
	var hosts []string
	add := func(host string, h http.Handler) error {
		if host == "" || hostname(host) != host || strings.ContainsAny(host, "/: \t\n") {
			return fmt.Errorf("invalid hostname %q", host)
		}
		if routes[host] != nil {
			return fmt.Errorf("duplicate hostname %q", host)
		}
		routes[host] = h
		hosts = append(hosts, host)
		return nil
	}
	for host, dir := range cfg.StaticSites {
		root := os.DirFS(dir)
		if _, err := fs.Stat(root, "index.html"); err != nil {
			return nil, nil, fmt.Errorf("site %s: %w", host, err)
		}
		if err := add(host, staticHandler(root)); err != nil {
			return nil, nil, err
		}
	}
	for host, target := range cfg.Redirects {
		if target == "" || hostname(target) != target || strings.ContainsAny(target, "/: \t\n") {
			return nil, nil, fmt.Errorf("invalid redirect target %q", target)
		}
		if host == target {
			return nil, nil, fmt.Errorf("redirect loop for %q", host)
		}
		if _, ok := cfg.Redirects[target]; ok {
			return nil, nil, fmt.Errorf("redirect target %q must be canonical", target)
		}
		if _, ok := cfg.StaticSites[target]; !ok && target != cfg.ExpenseHost {
			return nil, nil, fmt.Errorf("redirect target %q has no site", target)
		}
		if err := add(host, redirectHost(target)); err != nil {
			return nil, nil, err
		}
	}
	if cfg.ExpenseUsername == "" || cfg.ExpenseConfig.YNABToken == "" {
		return nil, nil, errors.New("expense username and YNAB token required")
	}
	if _, err := bcrypt.Cost([]byte(cfg.ExpensePasswordHash)); err != nil {
		return nil, nil, errors.New("expense password hash must be bcrypt")
	}
	app, err := ynabexpenseform.New(&cfg.ExpenseConfig)
	if err != nil {
		return nil, nil, err
	}
	if err := add(cfg.ExpenseHost, basicAuth(cfg.ExpenseUsername, cfg.ExpensePasswordHash, app)); err != nil {
		return nil, nil, err
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := routes[hostname(r.Host)]
		if h == nil {
			http.NotFound(w, r)
			return
		}
		h.ServeHTTP(w, r)
	}), hosts, nil
}

func basicAuth(username, hash string, next http.Handler) http.Handler {
	expected := sha256.Sum256([]byte(username))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "no-store")
		user, password, ok := r.BasicAuth()
		actual := sha256.Sum256([]byte(user))
		if !ok || subtle.ConstantTimeCompare(expected[:], actual[:]) != 1 || bcrypt.CompareHashAndPassword([]byte(hash), []byte(password)) != nil {
			w.Header().Set("WWW-Authenticate", `Basic realm="Expenses", charset="UTF-8"`)
			http.Error(w, "Unauthorized", http.StatusUnauthorized)
			return
		}
		next.ServeHTTP(w, r)
	})
}

// Suppress directory listings and hidden files while retaining FileServer's redirects,
// content types, range requests, and index.html handling.
func staticHandler(root fs.FS) http.Handler {
	files := http.FileServer(http.FS(root))
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" && r.Method != "HEAD" {
			w.Header().Set("Allow", "GET, HEAD")
			http.Error(w, "Method not allowed", 405)
			return
		}
		for _, part := range strings.Split(r.URL.Path, "/") {
			if strings.HasPrefix(part, ".") {
				http.NotFound(w, r)
				return
			}
		}
		name := strings.TrimPrefix(path.Clean("/"+r.URL.Path), "/")
		if name == "" {
			name = "."
		}
		info, err := fs.Stat(root, name)
		if err != nil {
			http.NotFound(w, r)
			return
		}
		if info.IsDir() {
			if _, err := fs.Stat(root, path.Join(name, "index.html")); err != nil {
				http.NotFound(w, r)
				return
			}
		}
		files.ServeHTTP(w, r)
	})
}

func redirectHost(host string) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		target := *r.URL
		target.Scheme, target.Host = "https", host
		http.Redirect(w, r, target.String(), http.StatusPermanentRedirect)
	})
}

func httpsRedirect(hosts []string, redirects map[string]string) http.Handler {
	allowed := make(map[string]bool)
	for _, host := range hosts {
		allowed[host] = true
	}
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		host := hostname(r.Host)
		if !allowed[host] {
			http.NotFound(w, r)
			return
		}
		target := *r.URL
		target.Scheme, target.Host = "https", host
		if canonical := redirects[host]; canonical != "" {
			target.Host = canonical
		}
		http.Redirect(w, r, target.String(), http.StatusPermanentRedirect)
	})
}

func serve(cfg Config, handler http.Handler, hosts []string) error {
	if cfg.HTTPAddress == "" {
		return errors.New("HTTPAddress required")
	}
	server := func(addr string, h http.Handler) *http.Server {
		return &http.Server{Addr: addr, Handler: h, ReadHeaderTimeout: 10 * time.Second, ReadTimeout: 30 * time.Second, WriteTimeout: 3 * time.Minute, IdleTimeout: 2 * time.Minute, MaxHeaderBytes: 1 << 20}
	}
	var servers []*http.Server
	errorsCh := make(chan error, 2)
	if cfg.HTTPSAddress != "" {
		if cfg.ACMECachePath == "" || cfg.ACMEEmail == "" {
			return errors.New("ACME cache path and email required for HTTPS")
		}
		if err := os.MkdirAll(cfg.ACMECachePath, 0700); err != nil {
			return err
		}
		manager := &autocert.Manager{Prompt: autocert.AcceptTOS, Email: cfg.ACMEEmail, Cache: autocert.DirCache(cfg.ACMECachePath), HostPolicy: autocert.HostWhitelist(hosts...)}
		if cfg.ACMEDirectoryURL != "" {
			manager.Client = &acme.Client{DirectoryURL: cfg.ACMEDirectoryURL}
		}
		tlsServer := server(cfg.HTTPSAddress, handler)
		tlsServer.TLSConfig = manager.TLSConfig()
		servers = append(servers, tlsServer)
		go func() { errorsCh <- tlsServer.ListenAndServeTLS("", "") }()
		handler = manager.HTTPHandler(httpsRedirect(hosts, cfg.Redirects))
	}
	httpServer := server(cfg.HTTPAddress, handler)
	servers = append(servers, httpServer)
	go func() { errorsCh <- httpServer.ListenAndServe() }()
	log.Printf("Serving %s on HTTP %s, HTTPS %s", strings.Join(hosts, ", "), cfg.HTTPAddress, cfg.HTTPSAddress)
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	var result error
	select {
	case <-ctx.Done():
	case result = <-errorsCh:
	}
	shutdown, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	for _, s := range servers {
		if err := s.Shutdown(shutdown); err != nil {
			s.Close()
		}
	}
	if errors.Is(result, http.ErrServerClosed) {
		return nil
	}
	return result
}
