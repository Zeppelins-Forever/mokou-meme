// Package web serves mokou's UI: server-rendered HTML, htmx for partial
// updates, and a little plain JavaScript for clipboard and keyboard.
package web

import (
	"context"
	"crypto/subtle"
	"embed"
	"encoding/json"
	"fmt"
	"html/template"
	"io/fs"
	"log"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"strings"
	"time"

	"mokou-meme/internal/ai"
	"mokou-meme/internal/jobs"
	"mokou-meme/internal/library"
)

//go:embed templates/*.html
var templateFS embed.FS

//go:embed static
var staticFS embed.FS

type Server struct {
	lib    *library.Library
	jobs   *jobs.Manager
	tmpl   *template.Template
	caPath string
	aiCli  *ai.Client
}

func New(lib *library.Library) (*Server, error) {
	s := &Server{lib: lib, jobs: jobs.NewManager(lib)}
	t, err := template.New("").Funcs(s.funcs()).ParseFS(templateFS, "templates/*.html")
	if err != nil {
		return nil, err
	}
	s.tmpl = t
	cfg := lib.Cfg
	s.aiCli = ai.NewClient(cfg.AI.BaseURL, cfg.AI.APIKey, time.Duration(cfg.AI.TimeoutSeconds)*time.Second)
	lib.SetEmbedder(&ai.QueryEmbedder{Client: s.aiCli, Model: cfg.AI.EmbedModel, Prefix: cfg.AI.EmbedQueryPrefix, Dims: cfg.AI.EmbedDims})
	return s, nil
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	static, _ := fs.Sub(staticFS, "static")
	fileServer := http.FileServer(http.FS(static))
	mux.Handle("GET /static/", http.StripPrefix("/static/", cacheStatic(fileServer)))

	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /results", s.handleResults)
	mux.HandleFunc("GET /m/{md5}", s.handleMeme)
	mux.HandleFunc("POST /m/{md5}/tags", s.handleAddTags)
	mux.HandleFunc("POST /m/{md5}/untag", s.handleRemoveTag)
	mux.HandleFunc("POST /m/{md5}/unreject", s.handleUnreject)
	mux.HandleFunc("POST /m/{md5}/fav", s.handleFav)
	mux.HandleFunc("POST /m/{md5}/text", s.handleText)
	mux.HandleFunc("POST /m/{md5}/move", s.handleMove)
	mux.HandleFunc("POST /m/{md5}/trash", s.handleTrash)
	mux.HandleFunc("POST /m/{md5}/retag", s.handleRetag)
	mux.HandleFunc("POST /bulk", s.handleBulk)
	mux.HandleFunc("GET /inbox", s.handleInbox)
	mux.HandleFunc("POST /inbox/sort", s.handleInboxSort)
	mux.HandleFunc("POST /upload", s.handleUpload)
	mux.HandleFunc("GET /jobs", s.handleJobs)
	mux.HandleFunc("GET /jobs/status", s.handleJobsStatus)
	mux.HandleFunc("POST /jobs/start", s.handleJobStart)
	mux.HandleFunc("POST /jobs/cancel", s.handleJobCancel)
	mux.HandleFunc("POST /jobs/dismiss", s.handleJobDismiss)
	mux.HandleFunc("GET /jobs/pill", s.handlePill)
	mux.HandleFunc("POST /pick", s.handlePick)
	mux.HandleFunc("POST /prefs", s.handlePrefs)
	mux.HandleFunc("GET /file/{md5}", s.handleFile)
	mux.HandleFunc("GET /png/{md5}", s.handlePNG)
	mux.HandleFunc("GET /thumb/{md5}", s.handleThumb)
	mux.HandleFunc("GET /ca.pem", s.handleCA)
	mux.HandleFunc("GET /healthz", func(w http.ResponseWriter, r *http.Request) { fmt.Fprintln(w, "ok") })

	var h http.Handler = mux
	h = s.sameOrigin(h)
	if u := s.lib.Cfg.Server.BasicAuthUser; u != "" {
		h = basicAuth(u, s.lib.Cfg.Server.BasicAuthPass, h)
	}
	// /healthz stays open so Docker can check the container without a password.
	withAuth := h
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/healthz" {
			mux.ServeHTTP(w, r)
			return
		}
		withAuth.ServeHTTP(w, r)
	})
}

func cacheStatic(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Cache-Control", "public, max-age=3600")
		h.ServeHTTP(w, r)
	})
}

// sameOrigin rejects cross-site form posts (simple CSRF protection for a
// LAN tool without accounts).
func (s *Server) sameOrigin(h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet && r.Method != http.MethodHead {
			if o := r.Header.Get("Origin"); o != "" && o != "null" {
				ou, err := url.Parse(o)
				if err != nil || ou.Host != r.Host {
					http.Error(w, "cross-origin request refused", http.StatusForbidden)
					return
				}
			}
			if r.Header.Get("Sec-Fetch-Site") == "cross-site" {
				http.Error(w, "cross-site request refused", http.StatusForbidden)
				return
			}
		}
		h.ServeHTTP(w, r)
	})
}

func basicAuth(user, pass string, h http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		u, p, ok := r.BasicAuth()
		if !ok || subtle.ConstantTimeCompare([]byte(u), []byte(user)) != 1 || subtle.ConstantTimeCompare([]byte(p), []byte(pass)) != 1 {
			w.Header().Set("WWW-Authenticate", `Basic realm="mokou-meme"`)
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		h.ServeHTTP(w, r)
	})
}

// Run serves until ctx is cancelled.
func (s *Server) Run(ctx context.Context, listen string, useTLS bool) error {
	cfg := s.lib.Cfg
	srv := &http.Server{Addr: listen, Handler: s.Handler(), ReadHeaderTimeout: 10 * time.Second}
	ln, err := net.Listen("tcp", listen)
	if err != nil {
		return err
	}
	scheme := "http"
	if useTLS {
		tc, caPath, err := EnsureTLS(filepath.Join(cfg.Root, "tls"), cfg.Server.TLSHosts)
		if err != nil {
			return fmt.Errorf("tls: %w", err)
		}
		srv.TLSConfig = tc
		s.caPath = caPath
		scheme = "https"
	}
	go s.lib.Watch(ctx, time.Duration(cfg.Server.RescanMinutes)*time.Minute, nil)
	go func() {
		<-ctx.Done()
		sctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		srv.Shutdown(sctx)
	}()
	printURLs(scheme, ln.Addr().(*net.TCPAddr), useTLS, cfg.Server.TLSHosts)
	if useTLS {
		err = srv.ServeTLS(ln, "", "")
	} else {
		err = srv.Serve(ln)
	}
	if err == http.ErrServerClosed {
		return nil
	}
	return err
}

func printURLs(scheme string, addr *net.TCPAddr, useTLS bool, tlsHosts []string) {
	if os.Getenv("MOKOU_IN_DOCKER") == "1" {
		log.Printf("mokou-meme is running in Docker. Open %s://<this server's LAN address>:<MOKOU_PORT>/ from any device,", scheme)
		if useTLS && len(tlsHosts) > 0 {
			log.Printf("  for example %s://%s:<MOKOU_PORT>/ (from MOKOU_TLS_HOSTS).", scheme, tlsHosts[0])
		}
		if useTLS {
			if len(tlsHosts) == 0 {
				log.Printf("Warning: MOKOU_TLS is on but MOKOU_TLS_HOSTS is empty; browsers will reject the certificate for your LAN address.")
			}
			log.Printf("To trust it on another device, open /ca.pem there once and install it as a trusted certificate.")
		}
		return
	}
	port := addr.Port
	if addr.IP.IsUnspecified() {
		log.Printf("mokou-meme is listening on all interfaces:")
		log.Printf("  %s://localhost:%d/", scheme, port)
		if addrs, err := net.InterfaceAddrs(); err == nil {
			for _, a := range addrs {
				if ipn, ok := a.(*net.IPNet); ok && ipn.IP.To4() != nil && !ipn.IP.IsLoopback() {
					log.Printf("  %s://%s:%d/", scheme, ipn.IP, port)
				}
			}
		}
	} else {
		log.Printf("mokou-meme is listening on %s://%s/", scheme, addr)
	}
	if useTLS {
		log.Printf("To trust it on another device, open /ca.pem there once and install it as a trusted certificate.")
	} else if addr.IP.IsUnspecified() {
		log.Printf("Note: other devices can browse, but copying images needs HTTPS. Set tls = true under [server] in mokou.toml (Docker: MOKOU_TLS=true).")
	}
}

func (s *Server) handleCA(w http.ResponseWriter, r *http.Request) {
	if s.caPath == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", "application/x-x509-ca-cert")
	w.Header().Set("Content-Disposition", `attachment; filename="mokou-meme-ca.crt"`)
	http.ServeFile(w, r, s.caPath)
}

// ---- response helpers ----

func (s *Server) render(w http.ResponseWriter, name string, data any) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	if err := s.tmpl.ExecuteTemplate(w, name, data); err != nil {
		log.Printf("template %s: %v", name, err)
	}
}

func isHTMX(r *http.Request) bool { return r.Header.Get("HX-Request") == "true" }

// trigger sets HX-Trigger events. A toast message is shown by app.js.
func trigger(w http.ResponseWriter, toast string, events ...string) {
	m := map[string]any{}
	if toast != "" {
		m["toast"] = map[string]string{"value": toast, "target": "body"}
	}
	for _, e := range events {
		m[e] = map[string]string{"target": "body"}
	}
	if len(m) == 0 {
		return
	}
	b, _ := json.Marshal(m)
	w.Header().Set("HX-Trigger", string(b))
}

func httpError(w http.ResponseWriter, r *http.Request, err error, code int) {
	if isHTMX(r) {
		trigger(w, "Error: "+err.Error())
		w.WriteHeader(http.StatusNoContent)
		return
	}
	http.Error(w, err.Error(), code)
}

func trimForm(r *http.Request, key string) string {
	return strings.TrimSpace(r.FormValue(key))
}
