package buddy

import (
	"encoding/base64"
	"os"
	"runtime"
	"strings"
	"testing"
)

func TestOpenCodeVersionFloor(t *testing.T) {
	if !tooOldOpenCode("opencode", "1.1.53") {
		t.Fatal("1.1.53 should need an upgrade")
	}
	if tooOldOpenCode("opencode", "1.1.54") {
		t.Fatal("1.1.54 should be allowed")
	}
	if tooOldOpenCode("codex", "1.0.0") {
		t.Fatal("other agents are not gated on the OpenCode floor")
	}
}

func TestWindowsTempUsesLongPath(t *testing.T) {
	if runtime.GOOS != "windows" {
		t.Skip("Windows only")
	}
	temp := os.Getenv("TEMP")
	if temp == "" {
		t.Skip("TEMP is empty")
	}
	short := shortPath(temp)
	env := BuildEnv([]string{"TEMP=" + short, "TMP=" + short, "TMPDIR=" + short, "PATH=C:\\Windows"})
	for _, name := range []string{"TEMP", "TMP", "TMPDIR"} {
		got := getEnv(env, name)
		if strings.Contains(got, "~") {
			t.Fatalf("%s still short: %s", name, got)
		}
		if longPath(got) != got {
			t.Fatalf("%s changed again: %s", name, got)
		}
	}
}

func TestRedactBase64Secrets(t *testing.T) {
	blob := base64.StdEncoding.EncodeToString([]byte("OPENAI_API_KEY=sk-secret-value-123"))
	out := Redact("payload " + blob + " OPENAI_API_KEY=keep-name")
	if strings.Contains(out, blob) || strings.Contains(out, "sk-secret-value-123") {
		t.Fatalf("base64 secret leaked: %s", out)
	}
	if !strings.Contains(out, "OPENAI_API_KEY=") {
		t.Fatalf("name missing: %s", out)
	}
	again := Redact(out)
	if again != out {
		t.Fatalf("second pass changed %q -> %q", out, again)
	}
}
