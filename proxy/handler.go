package proxy

import (
	"encoding/json"

	"emby-relay/auth"
	"emby-relay/config"

	"github.com/valyala/fasthttp"
)

type Handler struct {
	auth        auth.Authenticator
	client      *fasthttp.Client
	upstream    config.UpstreamConfig
	upstreamURL string
}

func New(upstream config.UpstreamConfig, authenticator auth.Authenticator) *Handler {
	return &Handler{
		auth:        authenticator,
		client:      &fasthttp.Client{NoDefaultUserAgentHeader: true},
		upstream:    upstream,
		upstreamURL: upstream.URL + "/emby/Users/AuthenticateByName",
	}
}

func (h *Handler) AuthenticateByName(ctx *fasthttp.RequestCtx) {
	body := ctx.PostBody()

	var bodyMap map[string]any
	if err := json.Unmarshal(body, &bodyMap); err != nil {
		ctx.Error("invalid JSON body", fasthttp.StatusBadRequest)
		return
	}

	downUser, _ := bodyMap["Username"].(string)
	downPw, _ := bodyMap["Pw"].(string)
	ctx.SetUserValue("user", downUser)

	if !h.auth.Authenticate(downUser, downPw) {
		ctx.Error("Invalid username or password", fasthttp.StatusUnauthorized)
		return
	}

	bodyMap["Username"] = h.upstream.Username
	bodyMap["Pw"] = h.upstream.Password

	upstreamBody, err := json.Marshal(bodyMap)
	if err != nil {
		ctx.Error("internal error", fasthttp.StatusInternalServerError)
		return
	}

	req := fasthttp.AcquireRequest()
	resp := fasthttp.AcquireResponse()
	defer fasthttp.ReleaseRequest(req)
	defer fasthttp.ReleaseResponse(resp)

	req.SetRequestURI(h.upstreamURL)
	req.Header.SetMethod("POST")
	req.SetBody(upstreamBody)

	for key, value := range ctx.Request.Header.All() {
		req.Header.SetBytesKV(key, value)
	}
	req.Header.SetContentLength(len(upstreamBody))

	if err := h.client.Do(req, resp); err != nil {
		ctx.Error("upstream request failed", fasthttp.StatusBadGateway)
		return
	}

	resp.CopyTo(&ctx.Response)
}
