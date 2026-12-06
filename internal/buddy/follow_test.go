package buddy

import (
	"strings"
	"testing"
)

// TestModelFollowsChatUnlessPinned 锁住没钉住的 Buddy 用 yoyo 当前的聊天模型，
// 人在 Buddy 页保存过的模型不跟着换。本地模型的环回地址写进这一次启动的环境。
func TestModelFollowsChatUnlessPinned(t *testing.T) {
	f := newFixture(t, func(o *Options) {
		o.YoyoChat = func() (string, string, string, string) {
			return "served", "local", "sk-local", "http://127.0.0.1:9/v1"
		}
	})
	id := f.withCustom(t, "alpha")
	_ = f.settings.save(func(s *Settings) {
		if s.Items == nil {
			s.Items = map[string]ItemConfig{}
		}
		cur := s.Items[id]
		cur.Model = "gpt-4.1"
		cur.ModelOrigin = ModelOriginAdopted
		s.Items[id] = cur
	})
	if got := f.m.Model(id); got != "served" {
		t.Fatalf("followed %q", got)
	}
	launch, err := f.m.Launch(id)
	if err != nil {
		t.Fatal(err)
	}
	if getEnv(launch.Env, "OPENAI_BASE_URL") != "http://127.0.0.1:9/v1" || getEnv(launch.Env, "OPENAI_API_KEY") != "sk-local" {
		t.Fatalf("env %v", launch.Env)
	}

	if _, err := f.m.Configure(id, ConfigPatch{Model: strPtr("own-model")}); err != nil {
		t.Fatal(err)
	}
	if got := f.m.Model(id); got != "own-model" {
		t.Fatalf("pinned %q", got)
	}
	launch, err = f.m.Launch(id)
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(getEnv(launch.Env, "OPENAI_BASE_URL"), "127.0.0.1") {
		t.Fatalf("pinned launch still pointed at the local model: %v", launch.Env)
	}
}

func strPtr(s string) *string { return &s }
