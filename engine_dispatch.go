package zen

import "net/http"

// ServeHTTP implements http.Handler.
func (e *Engine) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	if r == nil {
		e.handleError(w, nil, NewHTTPError(http.StatusBadRequest, "nil request"))
		return
	}

	if len(e.RouterGroup.middleware) == 0 {
		if e.maxRequestBody > 0 {
			if r.ContentLength > e.maxRequestBody {
				e.handleError(w, r, entityTooLargeError())
				return
			}
			if r.Body != nil {
				r.Body = http.MaxBytesReader(w, r.Body, e.maxRequestBody)
			}
		}
		e.router.ServeHTTP(w, r)
		return
	}

	handler, _ := e.router.Handler(r)
	c := Ctx{Response: w, Request: r, engine: e, state: acquireCtxState(), fallback: handler}
	defer releaseCtxState(c.state)
	if route, ok := handler.(*handlerAdapter); ok {
		setPathParams(r, route.params)
		if err := route.chain(c); err != nil {
			_ = c.Fail(err)
		}
		return
	}
	if err := e.globalChain(c); err != nil {
		_ = c.Fail(err)
	}
}

func (e *Engine) checkRequestBody(c Ctx) error {
	if c.Request == nil {
		return c.Next()
	}
	if c.Request.ContentLength > e.maxRequestBody {
		return entityTooLargeError()
	}
	if c.Request.Body != nil {
		c.Request.Body = http.MaxBytesReader(c.Response, c.Request.Body, e.maxRequestBody)
	}
	return c.Next()
}

func (e *Engine) serveFallback(c Ctx) error {
	c.fallback.ServeHTTP(c.Response, c.Request)
	return nil
}

func (e *Engine) rebuildGlobalChain() {
	chain := make([]HandlerFunc, 0, len(e.RouterGroup.middleware)+2)
	chain = append(chain, e.RouterGroup.middleware...)
	if e.maxRequestBody > 0 {
		chain = append(chain, e.checkRequestBody)
	}
	chain = append(chain, e.serveFallback)
	e.globalChain = compileChain(chain)
}

func (e *Engine) rebuildRouter() {
	router := http.NewServeMux()
	for _, route := range e.routes {
		router.Handle(route.pattern, e.newRouteAdapter(route))
	}
	e.router = router
}
