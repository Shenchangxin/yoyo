package buddy

import (
	"context"
	"testing"

	"github.com/Shenchangxin/yoyo/internal/acp"
)

func TestNativeLaunchNeedsVersionFloor(t *testing.T) {
	f := newFixture(t, func(o *Options) {
		o.LookPath = func(name string) (string, error) {
			if name == "claude" {
				return "/usr/local/bin/claude", nil
			}
			if name == "codex-acp" {
				return "/usr/bin/codex-acp", nil
			}
			return "", errNotFound
		}
		o.Run = func(_ context.Context, c Cmd) ([]byte, error) {
			if c.Launch.Command == "/usr/local/bin/claude" {
				return []byte("2.1.50 (Claude Code)"), nil
			}
			return []byte("1.0.0"), nil
		}
	})
	f.m.detectAll(context.Background())
	if _, _, _, ok := f.m.NativeLaunch("claude"); ok {
		t.Fatal("old claude CLI used native")
	}
	if l, err := f.m.Launch("codex"); err != nil || l.Command != "/usr/bin/codex-acp" {
		t.Fatalf("codex acp launch %+v %v", l, err)
	}

	f2 := newFixture(t, func(o *Options) {
		o.LookPath = func(name string) (string, error) {
			if name == "claude" {
				return "/usr/local/bin/claude", nil
			}
			return "", errNotFound
		}
		o.Run = func(context.Context, Cmd) ([]byte, error) { return []byte("2.1.200"), nil }
		o.Dial = func(context.Context, acp.Options) (*acp.Client, error) {
			t.Fatal("native probe dialed ACP")
			return nil, ErrNotInstalled
		}
	})
	f2.m.detectAll(context.Background())
	if _, err := f2.m.Probe(context.Background(), "claude"); err != nil {
		t.Fatal(err)
	}
	v, _ := f2.m.Get("claude")
	if v.State != StateOnline {
		t.Fatalf("native claude state %s %s", v.State, v.Detail)
	}
	launch, _, ver, ok := f2.m.NativeLaunch("claude")
	if !ok || ver != "2.1.200" || launch.Command != "/usr/local/bin/claude" {
		t.Fatalf("native launch ok=%v ver=%s cmd=%s", ok, ver, launch.Command)
	}
}

func TestZcodeMissingIsNotError(t *testing.T) {
	f := newFixture(t, nil)
	f.m.detectAll(context.Background())
	v, err := f.m.Get("zcode")
	if err != nil {
		t.Fatal(err)
	}
	if v.State != StateNotInstalled {
		t.Fatalf("missing zcode state %s detail %s", v.State, v.Detail)
	}
}
