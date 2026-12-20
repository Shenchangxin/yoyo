package acpworker

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
)

func TestPromptBlocksAddsImageOnlyWhenAsked(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "a.png")
	if err := os.WriteFile(path, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	msg := agentloop.UserMessage{Text: "看图", Parts: []agentloop.Part{{Type: "image", URL: path, MIME: "image/png"}}}
	off := promptBlocks("", []agentloop.UserMessage{msg}, false)
	if len(off) != 1 || off[0].Type != "text" {
		t.Fatalf("without image cap: %+v", off)
	}
	on := promptBlocks("", []agentloop.UserMessage{msg}, true)
	if len(on) != 2 || on[1].Type != "image" || on[1].MimeType != "image/png" || on[1].Data == "" {
		t.Fatalf("with image cap: %+v", on)
	}
}
