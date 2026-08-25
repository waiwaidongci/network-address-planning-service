package main

import (
	"context"
	"errors"
	"fmt"
	"github.com/waiwaidongci/network-address-planning-service/internal/adapter/ipamhttp"
	"github.com/waiwaidongci/network-address-planning-service/internal/application/ipamservice"
	"github.com/waiwaidongci/network-address-planning-service/internal/config"
	"github.com/waiwaidongci/network-address-planning-service/internal/infrastructure/ipammemory"
	"log/slog"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	svc := ipamservice.New(ipammemory.New())
	cfg, err := config.Load("configs/config.yaml")
	if err != nil {
		slog.Error("load config", "error", err)
		os.Exit(1)
	}
	addr := fmt.Sprintf("%s:%d", cfg.Host, cfg.Port)
	if override := os.Getenv("IPAM_ADDR"); override != "" {
		addr = override
	}
	srv := &http.Server{Addr: addr, Handler: ipamhttp.New(svc).Routes(), ReadHeaderTimeout: 5 * time.Second, ReadTimeout: 15 * time.Second, WriteTimeout: 15 * time.Second}
	go func() {
		slog.Info("ipam service started", "address", addr)
		if e := srv.ListenAndServe(); e != nil && !errors.Is(e, http.ErrServerClosed) {
			slog.Error("server stopped", "error", e)
			os.Exit(1)
		}
	}()
	ctx, stop := signal.NotifyContext(context.Background(), syscall.SIGINT, syscall.SIGTERM)
	defer stop()
	<-ctx.Done()
	shutdown, cancel := context.WithTimeout(context.Background(), time.Duration(cfg.ShutdownSeconds)*time.Second)
	defer cancel()
	if e := srv.Shutdown(shutdown); e != nil {
		fmt.Fprintln(os.Stderr, e)
	}
	slog.Info("ipam service stopped")
}
