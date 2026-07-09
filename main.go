package main

import (
	"fmt"
	"log"
	"strings"

	"emby-relay/auth"
	"emby-relay/config"
	"emby-relay/middleware"
	"emby-relay/proxy"

	"github.com/fasthttp/router"
	"github.com/valyala/fasthttp"
)

// quietLogger drops the benign "connection serving" errors that fasthttp emits
// when a client aborts a streaming connection mid-transfer. Media players
// routinely open multiple probe connections per video and kill the extras
// (seeking, re-ranging), so these writes fail with reset/aborted errors that
// are expected and not actionable. Everything else is logged as usual.
type quietLogger struct{}

func (quietLogger) Printf(format string, args ...any) {
	msg := fmt.Sprintf(format, args...)
	for _, benign := range []string{
		"forcibly closed",          // Windows: client reset
		"aborted by the software",  // Windows: local abort
		"connection reset by peer", // Linux/macOS
		"broken pipe",              // Linux/macOS
	} {
		if strings.Contains(msg, benign) {
			return
		}
	}
	log.Print(msg)
}

func main() {
	cfg, err := config.Load("config.yaml")
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	authenticator := auth.NewMapAuth(cfg.Accounts)
	h := proxy.New(cfg.Upstream, authenticator)

	r := router.New()
	r.POST("/emby/Users/AuthenticateByName", h.AuthenticateByName)
	r.NotFound = h.Proxy

	server := &fasthttp.Server{
		Handler: middleware.Log(r.Handler),
		Logger:  quietLogger{},
	}

	log.Printf("listening on :%d", cfg.Server.Port)
	log.Fatal(server.ListenAndServe(fmt.Sprintf(":%d", cfg.Server.Port)))
}
