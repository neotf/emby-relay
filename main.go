package main

import (
	"encoding/json"
	"fmt"
	"log"
	"os"
	"strings"

	"github.com/valyala/fasthttp"
	"gopkg.in/yaml.v3"
)

type Config struct {
	Server   ServerConfig      `yaml:"server"`
	Upstream UpstreamConfig    `yaml:"upstream"`
	Accounts map[string]string `yaml:"accounts"`
}

type ServerConfig struct {
	Port int `yaml:"port"`
}

type UpstreamConfig struct {
	URL      string `yaml:"url"`
	Username string `yaml:"username"`
	Password string `yaml:"password"`
}

func main() {
	data, err := os.ReadFile("config.yaml")
	if err != nil {
		log.Fatalf("failed to read config.yaml: %v", err)
	}

	var cfg Config
	if err := yaml.Unmarshal(data, &cfg); err != nil {
		log.Fatalf("failed to parse config.yaml: %v", err)
	}

	upstreamURL := fmt.Sprintf("%s/emby/Users/AuthenticateByName", cfg.Upstream.URL)
	client := &fasthttp.Client{}

	handler := func(ctx *fasthttp.RequestCtx) {
		remote := ctx.RemoteAddr().String()
		method := string(ctx.Method())
		path := string(ctx.RequestURI())
		ua := string(ctx.UserAgent())
		status := 0
		user := "-"
		detail := "-"

		defer func() {
			log.Printf("%s \"%s %s\" %d user=%s \"%s\" %s", remote, method, path, status, user, ua, detail)
		}()

		if !strings.EqualFold(string(ctx.Path()), "/emby/Users/AuthenticateByName") || method != "POST" {
			status = 419
			ctx.SetStatusCode(419)
			return
		}

		body := ctx.PostBody()

		var bodyMap map[string]any
		if err := json.Unmarshal(body, &bodyMap); err != nil {
			status = fasthttp.StatusBadRequest
			detail = fmt.Sprintf("invalid json: %v body=%s", err, string(body))
			ctx.Error("invalid JSON body", status)
			return
		}

		downUser, _ := bodyMap["Username"].(string)
		downPw, _ := bodyMap["Pw"].(string)
		user = downUser

		expectedPw, ok := cfg.Accounts[downUser]
		if !ok || expectedPw != downPw {
			status = fasthttp.StatusUnauthorized
			detail = "invalid credentials"
			ctx.Error("Invalid username or password", status)
			return
		}

		bodyMap["Username"] = cfg.Upstream.Username
		bodyMap["Pw"] = cfg.Upstream.Password

		upstreamBody, err := json.Marshal(bodyMap)
		if err != nil {
			status = fasthttp.StatusInternalServerError
			detail = fmt.Sprintf("marshal: %v", err)
			ctx.Error("internal error", status)
			return
		}

		req := fasthttp.AcquireRequest()
		resp := fasthttp.AcquireResponse()
		defer fasthttp.ReleaseRequest(req)
		defer fasthttp.ReleaseResponse(resp)

		req.SetRequestURI(upstreamURL)
		req.Header.SetMethod("POST")
		req.SetBody(upstreamBody)

		ctx.Request.Header.VisitAll(func(key, value []byte) {
			req.Header.SetBytesKV(key, value)
		})
		req.Header.SetContentLength(len(upstreamBody))

		if err := client.Do(req, resp); err != nil {
			status = fasthttp.StatusBadGateway
			detail = fmt.Sprintf("upstream: %v", err)
			ctx.Error("upstream request failed", status)
			return
		}

		status = resp.StatusCode()
		detail = fmt.Sprintf("content-length=%d", resp.Header.ContentLength())

		resp.CopyTo(&ctx.Response)
	}

	log.Printf("listening on :%d", cfg.Server.Port)
	log.Fatal(fasthttp.ListenAndServe(fmt.Sprintf(":%d", cfg.Server.Port), handler))
}
