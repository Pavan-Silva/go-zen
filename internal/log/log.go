// Package log provides internal logging for zen.
package log

import (
	"log"
	"os"
)

var logger = log.New(os.Stderr, "[ZEN] ", log.LstdFlags)

// DebugEnabled gates Debug output. It is false by default so debug messages
// do not reach stderr in normal operation. Set it during startup, before
// serving requests; concurrent writes to the flag are not synchronized.
var DebugEnabled bool

// Error logs a formatted error message.
func Error(format string, args ...any) {
	logger.Printf("ERROR: "+format, args...)
}

// Debug logs a formatted debug message only when DebugEnabled is true.
func Debug(format string, args ...any) {
	if !DebugEnabled {
		return
	}
	logger.Printf("DEBUG: "+format, args...)
}
