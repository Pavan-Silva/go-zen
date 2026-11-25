// Package log provides internal logging for zen.
package log

import (
	"log"
	"os"
)

var logger = log.New(os.Stderr, "[ZEN] ", log.LstdFlags)

// Error logs a formatted error message.
func Error(format string, args ...any) {
	logger.Printf("ERROR: "+format, args...)
}

// Debug logs a formatted debug message.
func Debug(format string, args ...any) {
	logger.Printf("DEBUG: "+format, args...)
}
