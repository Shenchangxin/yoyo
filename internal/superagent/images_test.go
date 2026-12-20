package superagent

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
)

func TestWithImagesReadsTicketFiles(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "shot.png")
	if err := os.WriteFile(path, []byte("png"), 0o644); err != nil {
		t.Fatal(err)
	}
	msg := withImages(agentloop.UserMessage{Text: "看 @file:" + path})
	if len(msg.Parts) != 1 || msg.Parts[0].URL != path {
		t.Fatalf("parts %+v", msg.Parts)
	}
	plain := withImages(agentloop.UserMessage{Text: "看 @file:" + filepath.Join(dir, "note.txt")})
	if len(plain.Parts) != 0 {
		t.Fatalf("non-image attached: %+v", plain.Parts)
	}
}
