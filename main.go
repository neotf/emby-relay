package main

import (
	"fmt"
	"log"

	"emby-relay/auth"
	"emby-relay/config"
	"emby-relay/middleware"
	"emby-relay/proxy"

	"github.com/fasthttp/router"
	"github.com/valyala/fasthttp"
)

func main() {
	cfg, err := config.Load("config.yaml")
	if err != nil {
		log.Fatalf("failed to load config: %v", err)
	}

	authenticator := auth.NewMapAuth(cfg.Accounts)
	h := proxy.New(cfg.Upstream, authenticator)

	r := router.New()
	r.NotFound = func(ctx *fasthttp.RequestCtx) {
		ctx.SetStatusCode(419)
	}
	r.POST("/emby/Users/AuthenticateByName", h.AuthenticateByName)

	log.Printf("listening on :%d", cfg.Server.Port)
	log.Fatal(fasthttp.ListenAndServe(
		fmt.Sprintf(":%d", cfg.Server.Port),
		middleware.Log(r.Handler),
	))
}
