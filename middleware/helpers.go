package middleware

import "github.com/Pavan-Silva/go-zen/v2"

// skipIfSkipped runs the skipper against the request. When it says to skip,
// it passes the request down the chain and reports true along with any
// downstream error so the calling middleware can propagate it.
func skipIfSkipped(c *zen.Ctx, skipper zen.SkipFunc) (bool, error) {
	if skipper != nil && skipper(c.Request) {
		return true, c.Next()
	}
	return false, nil
}
