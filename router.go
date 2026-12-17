package zen

import (
	"net/http"
	"net/url"
	"strings"
)

// handlerAdapter adapts a compiled chain to http.Handler.
type handlerAdapter struct {
	engine *Engine
	chain  HandlerFunc
	params []pathParam
}

func (a *handlerAdapter) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	state := acquireCtxState()
	defer releaseCtxState(state)

	c := Ctx{Response: w, Request: r, engine: a.engine, state: state}
	if err := a.chain(c); err != nil {
		_ = c.Fail(err)
	}
}

func (e *Engine) newRouteAdapter(route routeRegistration) *handlerAdapter {
	chain := make([]HandlerFunc, 0, len(e.RouterGroup.middleware)+len(route.middleware)+len(route.handlers)+1)
	chain = append(chain, e.RouterGroup.middleware...)
	if len(e.RouterGroup.middleware) > 0 && e.maxRequestBody > 0 {
		chain = append(chain, e.checkRequestBody)
	}
	chain = append(chain, route.middleware...)
	chain = append(chain, route.handlers...)

	return &handlerAdapter{
		engine: e,
		chain:  compileChain(chain),
		params: compilePathParams(route.pattern),
	}
}

type pathParam struct {
	name    string
	segment int
	multi   bool
}

func compilePathParams(pattern string) []pathParam {
	_, path, _ := strings.Cut(pattern, " ")
	segments := strings.Split(strings.TrimPrefix(path, "/"), "/")
	var params []pathParam
	for i, segment := range segments {
		if !strings.HasPrefix(segment, "{") || !strings.HasSuffix(segment, "}") {
			continue
		}
		name := strings.TrimSuffix(strings.TrimPrefix(segment, "{"), "}")
		if name == "$" {
			continue
		}
		multi := strings.HasSuffix(name, "...")
		name = strings.TrimSuffix(name, "...")
		params = append(params, pathParam{name: name, segment: i, multi: multi})
	}
	return params
}

func setPathParams(r *http.Request, params []pathParam) {
	if r == nil || r.URL == nil || len(params) == 0 {
		return
	}
	segments := strings.Split(strings.TrimPrefix(r.URL.EscapedPath(), "/"), "/")
	for _, param := range params {
		if param.segment >= len(segments) {
			continue
		}
		value := segments[param.segment]
		if param.multi {
			value = strings.Join(segments[param.segment:], "/")
		}
		if decoded, err := url.PathUnescape(value); err == nil {
			value = decoded
		}
		r.SetPathValue(param.name, value)
	}
}

// compileChain builds a nested closure chain where each middleware forwards to
// the next via Ctx.Next. Errors propagate through middleware; wrappers that
// replace Response should call Ctx.Fail to render errors while still installed.
func compileChain(chain []HandlerFunc) HandlerFunc {
	finalHandler := chain[len(chain)-1]
	for i := len(chain) - 2; i >= 0; i-- {
		nextHandler := finalHandler
		currentMiddleware := chain[i]
		finalHandler = func(c Ctx) error {
			c.next = nextHandler
			return currentMiddleware(c)
		}
	}
	return finalHandler
}
