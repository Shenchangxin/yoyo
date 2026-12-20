package acp

import (
	"bufio"
	"context"
	"io"
	"strings"
	"testing"
	"time"
)

func TestOversizedResponseFailsPendingCall(t *testing.T) {
	old := maxLine
	maxLine = 256
	t.Cleanup(func() { maxLine = old })

	cr, cw := io.Pipe()
	sr, sw := io.Pipe()
	conn := NewConn(cr, sw, ConnOptions{})
	t.Cleanup(func() { conn.Shutdown(ErrClosed) })

	go func() {
		r := bufio.NewReader(sr)
		_, _ = r.ReadBytes('\n')
		_, _ = cw.Write([]byte(`{"jsonrpc":"2.0","id":1,"result":{"pad":"` + strings.Repeat("x", 400) + `"}}` + "\n"))
	}()

	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	err := conn.Call(ctx, "session/prompt", map[string]any{"sessionId": "s"}, nil)
	if err == nil {
		t.Fatal("oversized response left the call hanging")
	}
	if ctx.Err() != nil {
		t.Fatalf("call waited until timeout: %v", err)
	}
}
