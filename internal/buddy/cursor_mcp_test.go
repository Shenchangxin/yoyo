package buddy

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

type cursorMemVault map[string]string

func (v cursorMemVault) GetStored(name string) (string, error) {
	s, ok := v[name]
	if !ok {
		return "", os.ErrNotExist
	}
	return s, nil
}

func (v cursorMemVault) Set(name, value string) {
	if value == "" {
		delete(v, name)
		return
	}
	v[name] = value
}

func TestCursorMCPStoresStayApart(t *testing.T) {
	root := t.TempDir()
	v := cursorMemVault{}
	m := New(Options{Root: root, Vault: v})
	if err := m.ensureCursorMCPStore("cursor"); err != nil {
		t.Fatal(err)
	}
	if err := m.ensureCursorMCPStore("cursor-b"); err != nil {
		t.Fatal(err)
	}
	login := []byte(`{"files":{"tokens":{"access_token":"tok-a","refresh_token":"ref-a"}}}`)
	if err := writeFile0600(m.cursorMCPStorePath("cursor"), login); err != nil {
		t.Fatal(err)
	}
	_ = m.writeCursorMCPVaultBytes("cursor", login)
	rawB, err := os.ReadFile(m.cursorMCPStorePath("cursor-b"))
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(rawB), "tok-a") {
		t.Fatal("second agent store was overwritten")
	}
}

func TestCursorMCPTicketLoginReachesNextTicket(t *testing.T) {
	root := t.TempDir()
	m := New(Options{Root: root, Vault: cursorMemVault{}})
	a := filepath.Join(root, "tickets", "a")
	b := filepath.Join(root, "tickets", "b")
	if _, err := m.PrepareCursorMCP("cursor", a); err != nil {
		t.Fatal(err)
	}
	projectA := filepath.Join(a, ".cursor-data", "projects", cursorSlugifyPath(a), cursorMCPAuthFile)
	login := []byte(`{"files":{"tokens":{"access_token":"tok-next","refresh_token":"ref-next"}}}`)
	if err := writeFile0600(projectA, login); err != nil {
		t.Fatal(err)
	}
	m.SyncCursorMCP("cursor", a)
	if _, err := m.PrepareCursorMCP("cursor", b); err != nil {
		t.Fatal(err)
	}
	projectB := filepath.Join(b, ".cursor-data", "projects", cursorSlugifyPath(b), cursorMCPAuthFile)
	got, err := os.ReadFile(projectB)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "tok-next") {
		t.Fatalf("ticket B missing login: %s", got)
	}
}

func TestCursorMCPTokenlessMergeKeepsLogin(t *testing.T) {
	root := t.TempDir()
	m := New(Options{Root: root, Vault: cursorMemVault{}})
	if err := m.ensureCursorMCPStore("cursor"); err != nil {
		t.Fatal(err)
	}
	login := []byte(`{"files":{"tokens":{"access_token":"keep-me","refresh_token":"keep-ref"}}}`)
	if err := writeFile0600(m.cursorMCPStorePath("cursor"), login); err != nil {
		t.Fatal(err)
	}
	ticket := filepath.Join(root, "tickets", "c")
	if _, err := m.PrepareCursorMCP("cursor", ticket); err != nil {
		t.Fatal(err)
	}
	project := filepath.Join(ticket, ".cursor-data", "projects", cursorSlugifyPath(ticket), cursorMCPAuthFile)
	if err := writeFile0600(project, []byte(`{"files":{"client":{"id":"x"}}}`)); err != nil {
		t.Fatal(err)
	}
	m.SyncCursorMCP("cursor", ticket)
	got, err := os.ReadFile(m.cursorMCPStorePath("cursor"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "keep-me") {
		t.Fatalf("tokenless merge cleared login: %s", got)
	}
}

func TestCursorMCPUserPathIsCopiedNotRewritten(t *testing.T) {
	root := t.TempDir()
	user := filepath.Join(root, "user-home", cursorMCPAuthFile)
	if err := os.MkdirAll(filepath.Dir(user), 0o700); err != nil {
		t.Fatal(err)
	}
	original := []byte(`{"files":{"tokens":{"access_token":"from-user","refresh_token":"from-user-ref"}}}`)
	if err := writeFile0600(user, original); err != nil {
		t.Fatal(err)
	}
	m := New(Options{
		Root:  root,
		Vault: cursorMemVault{},
		Settings: func() Settings {
			return Settings{Items: map[string]ItemConfig{"cursor": {Env: map[string]string{"MCP_AUTH": user}}}}
		},
	})
	ticket := filepath.Join(root, "tickets", "user")
	if _, err := m.PrepareCursorMCP("cursor", ticket); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(m.cursorMCPStorePath("cursor"))
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(string(got), "from-user") {
		t.Fatalf("store missing user login: %s", got)
	}
	back, err := os.ReadFile(user)
	if err != nil {
		t.Fatal(err)
	}
	if string(back) != string(original) {
		t.Fatalf("user mcp-auth.json was rewritten: %s", back)
	}
}

func TestCursorMCPLoginHintHasNoToken(t *testing.T) {
	root := t.TempDir()
	m := New(Options{Root: root, Vault: cursorMemVault{}})
	if err := m.ensureCursorMCPStore("cursor"); err != nil {
		t.Fatal(err)
	}
	if err := writeFile0600(m.cursorMCPStorePath("cursor"), []byte(`{"files":{"client":{"id":"x"}}}`)); err != nil {
		t.Fatal(err)
	}
	need := m.CursorMCPNeed("cursor")
	if need == nil || len(need.Servers) != 1 || need.Servers[0] != "files" {
		t.Fatalf("need = %+v", need)
	}
	if !strings.Contains(need.Command, "cursor-agent mcp login files") {
		t.Fatalf("command %q", need.Command)
	}
	low := strings.ToLower(need.Command)
	if strings.Contains(need.Command, "keep-me") || strings.Contains(low, "access_token") || strings.Contains(low, "refresh_token") {
		t.Fatalf("command leaked secret: %q", need.Command)
	}
}
