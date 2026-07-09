package proxy

import (
	"bufio"
	"bytes"
	"crypto/tls"
	"io"
	"net"

	"github.com/valyala/fasthttp"
)

// isWebSocketUpgrade reports whether the request is a WebSocket upgrade
// handshake (e.g. Emby's /embywebsocket endpoint).
func isWebSocketUpgrade(h *fasthttp.RequestHeader) bool {
	return bytes.EqualFold(h.Peek("Upgrade"), []byte("websocket"))
}

// WebSocket proxies a WebSocket connection to the upstream Emby server. It
// hijacks the downstream connection, replays the client's upgrade request to
// the upstream, and pipes bytes in both directions. The upstream's 101 response
// (including Sec-WebSocket-Accept) flows back through the pipe untouched, so no
// manual handshake parsing is required.
func (h *Handler) WebSocket(ctx *fasthttp.RequestCtx) {
	// Copy everything the hijack callback needs into locals — the callback runs
	// after the request handler returns and must not reference ctx members.
	upReq := fasthttp.AcquireRequest()
	ctx.Request.CopyTo(upReq)
	// fasthttp derives the written Host from the URI host, so rewrite both to
	// the upstream (CopyTo left them pointing at the downstream host).
	upReq.URI().SetHost(h.hostHeader)
	upReq.Header.SetHost(h.hostHeader)

	dialAddr := h.dialAddr
	serverName := h.serverName
	useTLS := h.tls

	ctx.HijackSetNoResponse(true)
	ctx.Hijack(func(down net.Conn) {
		defer fasthttp.ReleaseRequest(upReq)

		var (
			up  net.Conn
			err error
		)
		if useTLS {
			up, err = tls.Dial("tcp", dialAddr, &tls.Config{ServerName: serverName})
		} else {
			up, err = net.Dial("tcp", dialAddr)
		}
		if err != nil {
			return
		}
		defer up.Close()

		bw := bufio.NewWriter(up)
		if err := upReq.Write(bw); err != nil {
			return
		}
		if err := bw.Flush(); err != nil {
			return
		}

		errc := make(chan error, 2)
		go func() { _, e := io.Copy(up, down); errc <- e }()
		go func() { _, e := io.Copy(down, up); errc <- e }()
		<-errc
	})
}
