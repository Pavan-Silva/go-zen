package zen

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
