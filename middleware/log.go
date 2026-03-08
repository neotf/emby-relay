package middleware

import (
	"log"

	"github.com/valyala/fasthttp"
)

func Log(next fasthttp.RequestHandler) fasthttp.RequestHandler {
	return func(ctx *fasthttp.RequestCtx) {
		next(ctx)

		user, _ := ctx.UserValue("user").(string)
		if user == "" {
			user = "-"
		}

		log.Printf("%s \"%s %s\" %d user=%s \"%s\"",
			ctx.RemoteAddr(),
			ctx.Method(),
			ctx.RequestURI(),
			ctx.Response.StatusCode(),
			user,
			ctx.UserAgent(),
		)
	}
}
