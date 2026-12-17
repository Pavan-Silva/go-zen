package zen

import (
	"errors"
	"net/http"

	"github.com/Pavan-Silva/go-zen/v2/internal/log"
)

// handleError writes a single consistent error response for errors returned by
// handlers or engine-level checks.
func (e *Engine) handleError(w http.ResponseWriter, r *http.Request, err error) {
	state := acquireCtxState()
	defer releaseCtxState(state)

	c := Ctx{Response: w, Request: r, engine: e, state: state}
	e.renderError(&c, err)
}

// renderError writes err using the response and request currently held by c.
// It is called through Ctx.Fail so middleware wrappers see the error response.
func (e *Engine) renderError(c *Ctx, err error) {
	if e.ErrorHandler != nil {
		e.ErrorHandler(*c, err)
		return
	}

	method, path := "", ""
	if c.Request != nil {
		method = c.Request.Method
		if c.Request.URL != nil {
			path = c.Request.URL.Path
		}
	}

	explicit, explicitError := errors.AsType[*HTTPError](err)
	httpErr := explicit
	if httpErr == nil {
		httpErr = NewHTTPError(http.StatusInternalServerError, err.Error())
	}
	if !explicitError && isBodyTooLarge(err) {
		httpErr = entityTooLargeError()
	}

	status, message, data := httpErr.Status, httpErr.Message, httpErr.Data
	invalidStatus := status < 400
	if invalidStatus {
		status = http.StatusInternalServerError
	}

	if status >= 500 && status < 600 {
		log.Error("HTTP handler error: method=%s path=%s error=%v", method, path, err)
		if !explicitError || invalidStatus {
			message = http.StatusText(http.StatusInternalServerError)
		}
	}

	problem := ProblemDetails{
		Type:     problemTypeDefault,
		Title:    titleForStatus(status),
		Status:   status,
		Detail:   message,
		Instance: path,
	}
	if explicitError && !invalidStatus {
		if httpErr.Type != "" {
			problem.Type = httpErr.Type
		}
		if httpErr.Title != "" {
			problem.Title = httpErr.Title
		}
		problem.Data = data
		problem.Errors = httpErr.Errors
	}

	if renderErr := c.writeProblem(problem); renderErr != nil {
		log.Error("HTTP error response failed: method=%s path=%s error=%v", method, path, renderErr)
		if c.state == nil || !c.state.committed {
			c.writeProblemFallback(problem)
		}
	}
}
