package web

import (
	"context"
	"net/http"
	"slices"
	"sync"
	"time"
)

type serveLimits struct {
	header      time.Duration
	request     time.Duration
	answer      time.Duration
	idle        time.Duration
	event       time.Duration
	headerBytes int
	bodyBytes   int64
	streams     int
}

var defaultLimits = serveLimits{
	header:      10 * time.Second,
	request:     20 * time.Second,
	answer:      60 * time.Second,
	idle:        120 * time.Second,
	event:       10 * time.Second,
	headerBytes: 64 << 10,
	bodyBytes:   256 << 10,
	streams:     16,
}

func (l serveLimits) server(handler http.Handler) *http.Server {
	return &http.Server{Handler: handler, ReadHeaderTimeout: l.header, ReadTimeout: l.request,
		WriteTimeout: l.answer, IdleTimeout: l.idle, MaxHeaderBytes: l.headerBytes}
}

func (l serveLimits) onEachBody(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		r.Body = http.MaxBytesReader(w, r.Body, l.bodyBytes)
		next.ServeHTTP(w, r)
	})
}

type openStream struct {
	end context.CancelFunc
}

type deviceStreams struct {
	mu   sync.Mutex
	open map[string][]*openStream
}

func (d *deviceStreams) enter(device string, most int, end context.CancelFunc) (leave func()) {
	mine := &openStream{end: end}
	d.mu.Lock()
	defer d.mu.Unlock()
	if d.open == nil {
		d.open = map[string][]*openStream{}
	}
	streams := append(d.open[device], mine)
	for len(streams) > most {
		streams[0].end()
		streams = streams[1:]
	}
	d.open[device] = streams
	return func() { d.leave(device, mine) }
}

func (d *deviceStreams) leave(device string, gone *openStream) {
	d.mu.Lock()
	defer d.mu.Unlock()
	left := slices.DeleteFunc(slices.Clone(d.open[device]), func(s *openStream) bool { return s == gone })
	if len(left) == 0 {
		delete(d.open, device)
		return
	}
	d.open[device] = left
}

func (d *deviceStreams) count(device string) int {
	d.mu.Lock()
	defer d.mu.Unlock()
	return len(d.open[device])
}

func (s *Server) enterStream(r *http.Request) (limited *http.Request, leave func()) {
	ctx, end := context.WithCancel(r.Context())
	leaveDevice := s.streams.enter(deviceFrom(ctx).ID, s.limits.streams, end)
	return r.WithContext(ctx), func() {
		leaveDevice()
		end()
	}
}
