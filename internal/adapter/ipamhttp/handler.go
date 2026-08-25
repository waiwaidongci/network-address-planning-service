package ipamhttp

import (
	"context"
	"encoding/json"
	"fmt"
	"github.com/waiwaidongci/network-address-planning-service/internal/application/ipamservice"
	"github.com/waiwaidongci/network-address-planning-service/internal/domain/ipam"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"sync/atomic"
	"time"
)

type Handler struct {
	svc         *ipamservice.Service
	started     time.Time
	allocations atomic.Uint64
}

func New(s *ipamservice.Service) *Handler { return &Handler{svc: s, started: time.Now()} }
func (h *Handler) Routes() http.Handler {
	m := http.NewServeMux()
	m.HandleFunc("GET /healthz", h.health)
	m.HandleFunc("GET /readyz", h.ready)
	m.HandleFunc("GET /metrics", h.metrics)
	m.HandleFunc("GET /api/v1/spaces", h.spaces)
	m.HandleFunc("POST /api/v1/spaces", h.createSpace)
	m.HandleFunc("GET /api/v1/prefixes", h.prefixes)
	m.HandleFunc("POST /api/v1/prefixes", h.createPrefix)
	m.HandleFunc("GET /api/v1/leases", h.leases)
	m.HandleFunc("POST /api/v1/prefixes/{id}/allocate", h.allocate)
	m.HandleFunc("POST /api/v1/leases/{id}/renew", h.renew)
	m.HandleFunc("POST /api/v1/leases/{id}/release", h.release)
	m.HandleFunc("POST /api/v1/conflicts/scan", h.scan)
	if root := webRoot(); root != "" {
		m.Handle("GET /console/", http.StripPrefix("/console/", http.FileServer(http.Dir(root))))
	}
	return middleware(m)
}

func webRoot() string {
	for _, candidate := range []string{"web", filepath.Join("..", "web"), filepath.Join("..", "..", "web"), filepath.Join("..", "..", "..", "web")} {
		if info, err := os.Stat(filepath.Join(candidate, "index.html")); err == nil && !info.IsDir() {
			return candidate
		}
	}
	return ""
}
func (h *Handler) health(w http.ResponseWriter, _ *http.Request) {
	write(w, 200, map[string]any{"status": "ok", "uptime": time.Since(h.started).String()})
}
func (h *Handler) ready(w http.ResponseWriter, _ *http.Request) {
	write(w, 200, map[string]string{"status": "ready"})
}
func (h *Handler) metrics(w http.ResponseWriter, _ *http.Request) {
	w.Header().Set("Content-Type", "text/plain")
	fmt.Fprintf(w, "ipam_allocations_total %d\nipam_uptime_seconds %.0f\n", h.allocations.Load(), time.Since(h.started).Seconds())
}
func (h *Handler) spaces(w http.ResponseWriter, r *http.Request) {
	x, e := h.svc.ListSpaces(r.Context())
	if e != nil {
		fail(w, e, 500)
		return
	}
	write(w, 200, map[string]any{"items": x, "count": len(x)})
}
func (h *Handler) createSpace(w http.ResponseWriter, r *http.Request) {
	var x ipam.AddressSpace
	if e := decode(r, &x); e != nil {
		fail(w, e, 400)
		return
	}
	x, e := h.svc.CreateSpace(r.Context(), x)
	if e != nil {
		fail(w, e, 422)
		return
	}
	write(w, 201, x)
}
func (h *Handler) prefixes(w http.ResponseWriter, r *http.Request) {
	x, e := h.svc.ListPrefixes(r.Context())
	if e != nil {
		fail(w, e, 500)
		return
	}
	write(w, 200, map[string]any{"items": x, "count": len(x)})
}
func (h *Handler) createPrefix(w http.ResponseWriter, r *http.Request) {
	var x ipam.Prefix
	if e := decode(r, &x); e != nil {
		fail(w, e, 400)
		return
	}
	x, e := h.svc.CreatePrefix(r.Context(), x)
	if e != nil {
		fail(w, e, 422)
		return
	}
	write(w, 201, x)
}
func (h *Handler) leases(w http.ResponseWriter, r *http.Request) {
	x, e := h.svc.ListLeases(r.Context())
	if e != nil {
		fail(w, e, 500)
		return
	}
	write(w, 200, map[string]any{"items": x, "count": len(x)})
}
func (h *Handler) allocate(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ClientID, Site  string
		DurationSeconds int `json:"duration_seconds"`
	}
	if e := decode(r, &in); e != nil {
		fail(w, e, 400)
		return
	}
	d := time.Duration(in.DurationSeconds) * time.Second
	if in.DurationSeconds == 0 {
		d = time.Hour
	}
	x, e := h.svc.Allocate(r.Context(), r.PathValue("id"), in.ClientID, in.Site, d)
	if e != nil {
		fail(w, e, 409)
		return
	}
	h.allocations.Add(1)
	write(w, 201, x)
}
func (h *Handler) renew(w http.ResponseWriter, r *http.Request) {
	var in struct {
		DurationSeconds int `json:"duration_seconds"`
	}
	if e := decode(r, &in); e != nil {
		fail(w, e, 400)
		return
	}
	if in.DurationSeconds == 0 {
		in.DurationSeconds = 3600
	}
	x, e := h.svc.Renew(r.Context(), r.PathValue("id"), time.Duration(in.DurationSeconds)*time.Second)
	if e != nil {
		fail(w, e, 409)
		return
	}
	write(w, 200, x)
}
func (h *Handler) release(w http.ResponseWriter, r *http.Request) {
	x, e := h.svc.Release(r.Context(), r.PathValue("id"))
	if e != nil {
		fail(w, e, 409)
		return
	}
	write(w, 200, x)
}
func (h *Handler) scan(w http.ResponseWriter, r *http.Request) {
	x, e := h.svc.Scan(r.Context())
	if e != nil {
		fail(w, e, 500)
		return
	}
	write(w, 200, map[string]any{"items": x, "count": len(x)})
}
func decode(r *http.Request, v any) error {
	defer r.Body.Close()
	return json.NewDecoder(http.MaxBytesReader(nil, r.Body, 1<<20)).Decode(v)
}
func write(w http.ResponseWriter, s int, v any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(s)
	_ = json.NewEncoder(w).Encode(v)
}
func fail(w http.ResponseWriter, e error, s int) { write(w, s, map[string]string{"error": e.Error()}) }
func middleware(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.Header.Get("X-Request-ID")
		if id == "" {
			id = "ipam-" + strconv.FormatInt(time.Now().UnixNano(), 10)
		}
		w.Header().Set("X-Request-ID", id)
		ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
		defer cancel()
		next.ServeHTTP(w, r.WithContext(ctx))
	})
}
