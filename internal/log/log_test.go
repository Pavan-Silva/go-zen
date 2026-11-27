package log

import (
	"bytes"
	stdlog "log"
	"strings"
	"testing"
)

func TestDebugIsGated(t *testing.T) {
	origLogger, origEnabled := logger, DebugEnabled
	t.Cleanup(func() {
		logger, DebugEnabled = origLogger, origEnabled
	})

	var buf bytes.Buffer
	logger = stdlog.New(&buf, "", 0)

	DebugEnabled = false
	Debug("hidden %d", 1)
	if buf.Len() != 0 {
		t.Fatalf("disabled Debug wrote %q", buf.String())
	}

	DebugEnabled = true
	Debug("visible %d", 2)
	if got := buf.String(); !strings.Contains(got, "DEBUG: visible 2") {
		t.Fatalf("enabled Debug wrote %q", got)
	}

	Error("always %d", 3)
	if got := buf.String(); !strings.Contains(got, "ERROR: always 3") {
		t.Fatalf("Error was gated: %q", got)
	}
}
