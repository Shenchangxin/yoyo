// 锁住首次启动引导的判断：全新环境没配置，保存过服务商之后算已配置，Health 里带出同一个结果。

package app_test

import (
	"testing"

	"github.com/Shenchangxin/yoyo/internal/app"
)

// TestChatConfiguredFollowsProviders 锁住全新 home 下 ChatConfigured 为假，保存一家服务商后为真，并且 Health 的 chat_configured 与它一致。
func TestChatConfiguredFollowsProviders(t *testing.T) {
	t.Setenv("YOYO_API_KEY", "")
	t.Setenv("OPENAI_API_KEY", "")
	t.Setenv("ANTHROPIC_API_KEY", "")
	t.Setenv("DEEPSEEK_API_KEY", "")
	a, err := app.Open(t.TempDir(), evalsDir(t))
	if err != nil {
		t.Fatal(err)
	}
	defer a.Close()

	if a.ChatConfigured() {
		t.Fatalf("fresh home should not be configured, providers=%+v", a.ListChatProviders())
	}
	if got, _ := a.Health()["chat_configured"].(bool); got {
		t.Fatal("health chat_configured should be false on a fresh home")
	}

	if _, err := a.UpsertChatProvider(app.ChatProviderIn{
		Name: "OpenAI", Vendor: "openai", Endpoint: "https://api.openai.com/v1",
		Model: "gpt-4.1-mini", MakeDefault: true,
	}, "openai-key"); err != nil {
		t.Fatal(err)
	}
	if !a.ChatConfigured() {
		t.Fatal("should be configured after saving a provider")
	}
	if got, _ := a.Health()["chat_configured"].(bool); !got {
		t.Fatal("health chat_configured should be true after saving a provider")
	}
}

// TestChatConfiguredNilApp 锁住 nil 的 App 按已配置算，引导不会因此误弹。
func TestChatConfiguredNilApp(t *testing.T) {
	var a *app.App
	if !a.ChatConfigured() {
		t.Fatal("nil app must not trigger onboarding")
	}
}
