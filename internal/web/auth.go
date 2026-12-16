package web

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"os"
	"strings"
	"time"
)

const (
	deviceCookie   = "hive_device"
	secretHeader   = "X-Hive-Device"
	cookieMaxAge   = int(deviceLife / time.Second)
	loginHeader    = "Tailscale-User-Login"
	forwardedFor   = "X-Forwarded-For"
	codeBadRequest = "bad_request"
	codeUnpaired   = "unpaired"
	codeForbidden  = "forbidden"
	codeNotFound   = "not_found"
	codeRefused    = "refused"
	codeSlowDown   = "slow_down"
	codeFailed     = "failed"
)

type errorReply struct {
	Error string `json:"error"`
	Code  string `json:"code"`
}

func writeError(w http.ResponseWriter, status int, code, sentence string) {
	writeJSON(w, status, errorReply{Error: sentence, Code: code})
}

type routeClass int

const (
	routePaired routeClass = iota
	routeOpen
	routeAdmin
)

func classOf(r *http.Request) routeClass {
	path := r.URL.Path
	switch {
	case strings.HasPrefix(path, "/admin/"):
		return routeAdmin
	case path == "/pair", path == "/api/pair", path == "/static/pair.js", path == "/static/pair.css",
		path == "/favicon.ico", path == "/manifest.webmanifest", strings.HasPrefix(path, "/icons/"):
		return routeOpen
	}
	return routePaired
}

func needsSecret(r *http.Request) bool {
	return !opensWithTheCookieAlone(r)
}

func opensWithTheCookieAlone(r *http.Request) bool {
	if r.Method != http.MethodGet && r.Method != http.MethodHead {
		return false
	}
	path := r.URL.Path
	if path == "/" {
		return true
	}
	return strings.HasPrefix(path, "/static/") && !strings.Contains(path, "..")
}

type deviceKey struct{}

func deviceFrom(ctx context.Context) Device {
	d, _ := ctx.Value(deviceKey{}).(Device)
	return d
}

func (s *Server) guard(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		local, allowed := s.origin(r)
		if !allowed {
			writeError(w, http.StatusForbidden, codeForbidden, "this address isn't one hive serve answers to; `hive serve --host <name>` adds the name the phone uses")
			return
		}
		class := classOf(r)
		if class == routeAdmin {
			s.guardAdmin(w, r, local, next)
			return
		}
		if sentence := s.loginRefusal(r, local); sentence != "" {
			writeError(w, http.StatusForbidden, codeForbidden, sentence)
			return
		}
		if status, sentence := fetchRefusal(r); sentence != "" {
			code := codeForbidden
			if status == http.StatusBadRequest {
				code = codeBadRequest
			}
			writeError(w, status, code, sentence)
			return
		}
		if class == routeOpen {
			next.ServeHTTP(w, r)
			return
		}
		device, paired := s.access.deviceOf(cookieValue(r))
		if !paired || (needsSecret(r) && !device.holdsSecret(r.Header.Get(secretHeader))) {
			s.unpaired(w, r)
			return
		}
		ctx, end := context.WithTimeout(context.WithValue(r.Context(), deviceKey{}, device), s.access.lifeLeft(device))
		defer end()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}

func proxied(r *http.Request) bool {
	for name := range r.Header {
		if name == forwardedFor || strings.HasPrefix(name, "Tailscale-") || strings.HasPrefix(name, "X-Forwarded-") {
			return true
		}
	}
	return false
}

func fromLoopback(r *http.Request) bool {
	peer, err := netip.ParseAddrPort(r.RemoteAddr)
	return err == nil && peer.Addr().Unmap().IsLoopback()
}

func (s *Server) origin(r *http.Request) (local, allowed bool) {
	local, allowed = s.hostAllowed(r.Host)
	return local && fromLoopback(r) && !proxied(r), allowed
}

func (s *Server) hostAllowed(hostport string) (local, allowed bool) {
	host, port := splitHost(hostport)
	if isLoopback(host) {
		return true, port == s.port
	}
	public, _ := s.access.public()
	return false, public != "" && normalHost(host) == public && (port == "" || port == "443")
}

func splitHost(hostport string) (host, port string) {
	host, port, err := net.SplitHostPort(hostport)
	if err != nil {
		return strings.Trim(hostport, "[]"), ""
	}
	return host, port
}

func (s *Server) loginRefusal(r *http.Request, local bool) string {
	_, login := s.access.public()
	if local || login == "" {
		return ""
	}
	if !fromLoopback(r) {
		return "a request straight from another machine can't prove a Tailscale login; use the address `tailscale serve` gives"
	}
	if sameText(r.Header.Get(loginHeader), login) {
		return ""
	}
	return "this Tailscale login isn't the one hive serve allows"
}

func fetchRefusal(r *http.Request) (int, string) {
	origin := r.Header.Get("Origin")
	if origin != "" && !sameOrigin(origin, r.Host) {
		return http.StatusForbidden, "this request comes from another site"
	}
	if r.Method == http.MethodGet || r.Method == http.MethodHead {
		data := strings.HasPrefix(r.URL.Path, "/api/") || strings.HasPrefix(r.URL.Path, "/static/")
		if site := r.Header.Get("Sec-Fetch-Site"); data && site != "" && site != "same-origin" {
			return http.StatusForbidden, "this request comes from another site"
		}
		return 0, ""
	}
	if origin == "" {
		return http.StatusForbidden, "this request doesn't say which site it comes from"
	}
	if kind, _, _ := mime.ParseMediaType(r.Header.Get("Content-Type")); kind != "application/json" {
		return http.StatusBadRequest, "send the request as application/json"
	}
	return 0, ""
}

func sameOrigin(origin, host string) bool {
	u, err := url.Parse(origin)
	if err != nil || u.Host == "" {
		return false
	}
	return strings.EqualFold(normalHost(u.Host), normalHost(host))
}

func cookieValue(r *http.Request) string {
	c, err := r.Cookie(deviceCookie)
	if err != nil {
		return ""
	}
	return c.Value
}

func (s *Server) unpaired(w http.ResponseWriter, r *http.Request) {
	const sentence = "this device isn't paired; run `hive serve pair` on the machine and open its link"
	if r.Method == http.MethodGet && r.URL.Path == "/" {
		s.writePairPage(w, http.StatusUnauthorized)
		return
	}
	writeError(w, http.StatusUnauthorized, codeUnpaired, sentence)
}

func (s *Server) writePairPage(w http.ResponseWriter, status int) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-store")
	w.WriteHeader(status)
	w.Write(s.pages.Pair())
}

func (s *Server) handlePairPage(w http.ResponseWriter, r *http.Request) {
	s.writePairPage(w, http.StatusOK)
}

func (s *Server) handleIndex(w http.ResponseWriter, r *http.Request) {
	w.Header().Set("Content-Type", "text/html; charset=utf-8")
	w.Header().Set("Cache-Control", "no-cache")
	w.Write(s.pages.Index())
}

type pairRequest struct {
	Code   string `json:"code"`
	Device string `json:"device"`
}

type pairReply struct {
	Secret string `json:"secret"`
}

func (s *Server) handlePair(w http.ResponseWriter, r *http.Request) {
	var req pairRequest
	if !readJSON(w, r, &req) {
		return
	}
	paired, err := s.access.pair(req.Code, req.Device, cookieValue(r))
	issued, device := paired.issued, paired.device
	switch {
	case errors.Is(err, errTooManyTrys):
		writeError(w, http.StatusTooManyRequests, codeSlowDown, err.Error())
		return
	case errors.Is(err, errWrongCode):
		s.logf("web: a wrong pair code from %q", deviceName(req.Device))
		writeError(w, http.StatusUnauthorized, codeUnpaired, err.Error())
		return
	case err != nil:
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	local, _ := s.origin(r)
	http.SetCookie(w, &http.Cookie{Name: deviceCookie, Value: issued.cookie, Path: "/", MaxAge: cookieMaxAge,
		HttpOnly: true, Secure: !local, SameSite: http.SameSiteStrictMode})
	s.logf("web: paired device %s %q", device.ID, device.Name)
	for _, old := range paired.replaced {
		s.dropStreams(old.ID)
		s.logf("web: device %s %q paired again as %s; the old entry is removed", old.ID, old.Name, device.ID)
	}
	writeJSON(w, http.StatusOK, pairReply{Secret: issued.secret})
}

func (s *Server) handleUnpair(w http.ResponseWriter, r *http.Request) {
	device := deviceFrom(r.Context())
	if _, err := s.access.revoke(device.ID); err != nil {
		writeError(w, http.StatusInternalServerError, codeFailed, err.Error())
		return
	}
	s.dropStreams(device.ID)
	local, _ := s.origin(r)
	http.SetCookie(w, &http.Cookie{Name: deviceCookie, Value: "", Path: "/", MaxAge: -1,
		HttpOnly: true, Secure: !local, SameSite: http.SameSiteStrictMode})
	s.logf("web: device %s %q unpaired itself", device.ID, device.Name)
	writeJSON(w, http.StatusOK, struct{}{})
}

func refuseBody(w http.ResponseWriter, err error) {
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge):
		writeError(w, http.StatusBadRequest, codeBadRequest, fmt.Sprintf("the request is larger than %d KiB", tooLarge.Limit>>10))
	case errors.Is(err, os.ErrDeadlineExceeded):
		writeError(w, http.StatusRequestTimeout, codeBadRequest, "the request took too long to arrive")
	default:
		writeError(w, http.StatusBadRequest, codeBadRequest, "the request ended before all of it arrived")
	}
}

func readJSON(w http.ResponseWriter, r *http.Request, into any) bool {
	body, err := io.ReadAll(r.Body)
	if err != nil {
		refuseBody(w, err)
		return false
	}
	if len(body) == 0 {
		body = []byte("{}")
	}
	if err := json.Unmarshal(body, into); err != nil {
		writeError(w, http.StatusBadRequest, codeBadRequest, "the request isn't the JSON this call takes")
		return false
	}
	return true
}
