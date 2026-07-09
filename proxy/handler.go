package proxy

import (
	"encoding/json"
	"io"
	"net/url"
	"strings"

	"emby-relay/auth"
	"emby-relay/config"

	"github.com/valyala/fasthttp"
)

type Handler struct {
	auth        auth.Authenticator
	client      *fasthttp.Client
	upstream    config.UpstreamConfig
	upstreamURL string // full URL of AuthenticateByName endpoint

	baseURL    string // scheme://host[:port], no trailing slash
	hostHeader string // upstream host[:port] as configured, used for Host header
	dialAddr   string // host:port, used for WebSocket dialing
	serverName string // bare hostname, used for TLS ServerName
	tls        bool   // upstream uses https
}

func New(upstream config.UpstreamConfig, authenticator auth.Authenticator) *Handler {
	base := strings.TrimRight(upstream.URL, "/")

	h := &Handler{
		auth: authenticator,
		client: &fasthttp.Client{
			NoDefaultUserAgentHeader: true,
			StreamResponseBody:       true,
			// Stream every response body (constant per-connection memory, no
			// backpressure gaps). For fixed Content-Length responses fasthttp
			// only switches to streaming once the body exceeds
			// MaxResponseBodySize — it reads that many bytes, gets
			// ErrBodyTooLarge, and hands back a streaming reader. The default 0
			// disables that check entirely, so bodies would be fully buffered
			// in memory. Setting it to 1 makes anything larger than a byte
			// stream. (Chunked/identity responses already stream regardless.)
			MaxResponseBodySize: 1,
		},
		upstream:    upstream,
		upstreamURL: base + "/emby/Users/AuthenticateByName",
		baseURL:     base,
	}

	if u, err := url.Parse(base); err == nil {
		h.tls = u.Scheme == "https"
		h.hostHeader = u.Host
		h.serverName = u.Hostname()
		port := u.Port()
		if port == "" {
			if h.tls {
				port = "443"
			} else {
				port = "80"
			}
		}
		h.dialAddr = h.serverName + ":" + port
	}

	return h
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
	ctx.Request.Header.CopyTo(&req.Header)
	req.SetRequestURI(h.upstreamURL)
	req.Header.SetMethod("POST")
	req.SetBody(upstreamBody)
	req.Header.SetContentLength(len(upstreamBody))
	req.Header.SetHost(h.hostHeader)

	h.forward(ctx, req)
}

// Proxy transparently forwards any non-login request to the upstream Emby
// server. Because the downstream client holds the upstream's real access token
// after login, no token/userId rewriting is needed.
func (h *Handler) Proxy(ctx *fasthttp.RequestCtx) {
	if isWebSocketUpgrade(&ctx.Request.Header) {
		h.WebSocket(ctx)
		return
	}

	req := fasthttp.AcquireRequest()
	ctx.Request.Header.CopyTo(&req.Header)
	req.SetRequestURI(h.baseURL + string(ctx.RequestURI()))
	req.Header.SetMethod(string(ctx.Method()))
	if body := ctx.PostBody(); len(body) > 0 {
		req.SetBody(body)
	}
	req.Header.SetHost(h.hostHeader)

	h.forward(ctx, req)
}

// forward executes req against the upstream and streams the response back to
// the downstream client without buffering the whole body in memory.
func (h *Handler) forward(ctx *fasthttp.RequestCtx, req *fasthttp.Request) {
	resp := fasthttp.AcquireResponse()

	if err := h.client.Do(req, resp); err != nil {
		fasthttp.ReleaseResponse(resp)
		fasthttp.ReleaseRequest(req)
		ctx.Error("upstream request failed", fasthttp.StatusBadGateway)
		return
	}

	resp.Header.CopyTo(&ctx.Response.Header)
	ctx.Response.SetStatusCode(resp.StatusCode())
	ctx.SetBodyStream(
		&respReleaser{r: resp.BodyStream(), req: req, resp: resp},
		resp.Header.ContentLength(),
	)
}

// respReleaser adapts a streamed upstream response body into an io.ReadCloser.
// fasthttp calls Close after writing the body to the downstream connection, at
// which point the pooled request/response are safely returned to their pools.
type respReleaser struct {
	r    io.Reader
	req  *fasthttp.Request
	resp *fasthttp.Response
}

func (rr *respReleaser) Read(p []byte) (int, error) { return rr.r.Read(p) }

func (rr *respReleaser) Close() error {
	fasthttp.ReleaseResponse(rr.resp)
	fasthttp.ReleaseRequest(rr.req)
	return nil
}
