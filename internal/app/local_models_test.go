package app

import (
	"os"
	"path/filepath"
	"testing"

	"github.com/Shenchangxin/yoyo/internal/localmodels"
	"github.com/Shenchangxin/yoyo/internal/runtime"
)

// TestProjectLocalModelBecomesChatProvider 锁住探活通过的本地模型进入聊天连接，
// 卸下后从列表消失，并且设置页不能把这条连接当成普通供应商改写。
func TestProjectLocalModelBecomesChatProvider(t *testing.T) {
	t.Setenv("YOYO_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	a, err := Open(t.TempDir(), evalsDir(t))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	a.projectLocal([]localmodels.Ready{{
		LibraryID: "m:Q4", Name: "Local M", ServedModel: "served",
		BaseURL: "http://127.0.0.1:9/v1", APIKey: "sk-local", ContextTokens: 65536,
	}})
	var found bool
	for _, p := range a.ListChatProviders() {
		if p.Vendor == "local" && p.Model == "served" && p.Endpoint == "http://127.0.0.1:9/v1" && p.HasKey {
			found = true
		}
	}
	if !found {
		t.Fatalf("providers %+v", a.ListChatProviders())
	}
	if got := runtime.ModelContextWindow("served"); got != 65536 {
		t.Fatalf("window %d", got)
	}
	if _, err := a.UpsertChatProvider(ChatProviderIn{ID: localmodels.ConnectionID("m:Q4"), Vendor: "local", Model: "x"}, "nope"); err == nil {
		t.Fatal("settings upsert should refuse a local connection")
	}
	a.projectLocal(nil)
	for _, p := range a.ListChatProviders() {
		if p.Vendor == "local" {
			t.Fatalf("unloaded model still listed: %+v", p)
		}
	}
	if localmodels.Window("served") != 0 {
		t.Fatal("window was kept after unload")
	}
}

func evalsDir(t *testing.T) string {
	t.Helper()
	wd, err := os.Getwd()
	if err != nil {
		t.Fatal(err)
	}
	abs, err := filepath.Abs(filepath.Join(wd, "..", "..", "evals"))
	if err != nil {
		t.Fatal(err)
	}
	return abs
}
