package web

import (
	"context"
	"errors"
	"fmt"
	"net"
	"net/http"
	"os"
	"strconv"
	"syscall"
	"time"
)

const (
	DefaultAddr     = "127.0.0.1:7878"
	RemoteFlag      = "i-know-this-is-remote-shell-access"
	APIVersion      = 2
	shutdownLimit   = 5 * time.Second
	faviconCacheAge = "max-age=86400"
)

type Config struct {
	Addr        string
	AllowRemote bool
	Version     string
	DataDir     string
	Host        string
	Login       string
	Pages       Pages
	StaticDir   string
	Backend     Backend
	DBPath      string
	Logf        func(format string, args ...any)
	Now         func() time.Time
}

type Pages struct {
	Static http.Handler
	Index  func() []byte
	Pair   func() []byte
}

type Server struct {
	cfg      Config
	started  time.Time
	access   *access
	adminKey string
	port     string
	pages    Pages
	hub      *hub
	panes    *paneHub
	watch    *versionWatch

	limits    serveLimits
	streams   deviceStreams
	panesBusy paneLocks
	keySettle time.Duration
}

func (s *Server) logf(format string, args ...any) {
	if s.cfg.Logf != nil {
		s.cfg.Logf(format, args...)
	}
}

func New(cfg Config) (*Server, error) {
	if cfg.Addr == "" {
		cfg.Addr = DefaultAddr
	}
	if cfg.Now == nil {
		cfg.Now = time.Now
	}
	if err := ValidateAddr(cfg.Addr, cfg.AllowRemote); err != nil {
		return nil, err
	}
	access, err := openAccess(AccessPath(cfg.DataDir), cfg.Now)
	if err != nil {
		return nil, err
	}
	if err := access.setPublic(cfg.Host, cfg.Login); err != nil {
		return nil, err
	}
	adminKey, err := newSecret()
	if err != nil {
		return nil, err
	}
	_, port, _ := net.SplitHostPort(cfg.Addr)
	pages := cfg.Pages
	if pages.Static == nil || pages.Index == nil || pages.Pair == nil {
		assets := NewAssets(cfg.StaticDir)
		pages = Pages{Static: assets.Handler(), Index: assets.Index, Pair: assets.PairPage}
	}
	s := &Server{cfg: cfg, started: cfg.Now(), access: access, adminKey: adminKey, port: port, pages: pages,
		limits: defaultLimits, keySettle: keySettle}
	if cfg.Backend != nil {
		if cfg.DBPath != "" {
			if s.watch, err = openVersionWatch(cfg.DBPath); err != nil {
				s.logf("web: no change watch on the database, so changes show within 1.5 s: %v", err)
				s.watch = nil
			}
		}
		s.hub = newHub(cfg.Backend, cfg.Now, s.watch, s.logf)
		s.panes = newPaneHub(cfg.Backend.Capture, cfg.Now)
	}
	return s, nil
}

func ValidateAddr(addr string, allowRemote bool) error {
	host, port, err := net.SplitHostPort(addr)
	if err != nil {
		return fmt.Errorf("%q isn't an address: write it as 127.0.0.1:7878", addr)
	}
	if n, err := strconv.Atoi(port); err != nil || n < 0 || n > 65535 {
		return fmt.Errorf("%q isn't a port", port)
	}
	if isLoopback(host) || allowRemote {
		return nil
	}
	return fmt.Errorf("hive serve listens on 127.0.0.1 only: whoever reaches %s can type into your agents, "+
		"which is a shell on this machine. Reach it from a phone with `tailscale serve`, or pass --%s to listen there anyway",
		addr, RemoteFlag)
}

func isLoopback(host string) bool {
	if host == "localhost" {
		return true
	}
	ip := net.ParseIP(host)
	return ip != nil && ip.IsLoopback()
}

func (s *Server) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/version", s.handleVersion)
	mux.HandleFunc("GET /{$}", s.handleIndex)
	mux.HandleFunc("GET /pair", s.handlePairPage)
	mux.HandleFunc("POST /api/pair", s.handlePair)
	mux.HandleFunc("POST /api/unpair", s.handleUnpair)
	mux.HandleFunc("POST /admin/pair", s.handleAdminPair)
	mux.HandleFunc("GET /admin/devices", s.handleAdminDevices)
	mux.HandleFunc("POST /admin/revoke", s.handleAdminRevoke)
	if s.hub != nil {
		s.mountAPI(mux)
	}
	mux.Handle("GET /static/", s.pages.Static)
	mux.Handle("GET /icons/", s.pages.Static)
	mux.Handle("GET /manifest.webmanifest", s.pages.Static)
	mux.HandleFunc("GET /favicon.ico", handleFavicon)
	return s.limits.onEachBody(securityHeaders(withEncoding(s.guard(s.answerBrokenCalls(mux)))))
}

func handleFavicon(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Cache-Control", faviconCacheAge)
	w.WriteHeader(http.StatusNoContent)
}

type versionReply struct {
	Version   string `json:"version"`
	StartedAt int64  `json:"started_at"`
	API       int    `json:"api"`
}

func (s *Server) handleVersion(w http.ResponseWriter, r *http.Request) {
	writeJSON(w, http.StatusOK, versionReply{Version: s.cfg.Version, StartedAt: s.started.UnixMilli(), API: APIVersion})
}

func securityHeaders(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		h := w.Header()
		h.Set("Content-Security-Policy", "default-src 'self'; frame-ancestors 'none'; base-uri 'none'")
		h.Set("X-Content-Type-Options", "nosniff")
		h.Set("Referrer-Policy", "no-referrer")
		next.ServeHTTP(w, r)
	})
}

func (s *Server) Run(ctx context.Context, ready func(State)) error {
	statePath := StatePath(s.cfg.DataDir)
	listener, err := net.Listen("tcp", s.cfg.Addr)
	if err != nil {
		return listenError(err, s.cfg.Addr, statePath)
	}
	_, s.port, _ = net.SplitHostPort(listener.Addr().String())
	state := State{PID: os.Getpid(), Addr: listener.Addr().String(), Version: s.cfg.Version,
		StartedAt: s.started.UnixMilli(), AdminKey: s.adminKey}
	if err := WriteState(statePath, state); err != nil {
		listener.Close()
		return err
	}
	defer RemoveState(statePath, state.PID)

	srv := s.limits.server(s.Handler())
	if s.hub != nil {
		go s.hub.run(ctx)
		srv.RegisterOnShutdown(s.closeStreams)
	}
	defer s.Close()
	served := make(chan error, 1)
	go func() { served <- srv.Serve(listener) }()
	if ready != nil {
		ready(state)
	}
	select {
	case err := <-served:
		return err
	case <-ctx.Done():
	}
	return shutdown(srv)
}

func shutdown(srv *http.Server) error {
	ctx, cancel := context.WithTimeout(context.Background(), shutdownLimit)
	defer cancel()
	if err := srv.Shutdown(ctx); err != nil {
		return srv.Close()
	}
	return nil
}

func listenError(err error, addr, statePath string) error {
	if !errors.Is(err, syscall.EADDRINUSE) {
		return err
	}
	if running, ok, _ := RunningState(statePath); ok {
		return fmt.Errorf("hive serve already runs at %s (pid %d); `hive serve stop` stops it", running.URL(), running.PID)
	}
	return fmt.Errorf("%s is in use by another program; pass --addr with a free port", addr)
}

func (s *Server) closeStreams() {
	s.hub.close()
	s.panes.close()
}

func (s *Server) dropStreams(device string) {
	if s.hub != nil {
		s.hub.dropDevice(device)
		s.panes.dropDevice(device)
	}
}

func (s *Server) Close() {
	if s.hub != nil {
		s.closeStreams()
	}
	if s.watch != nil {
		s.watch.close()
	}
}
