package openaivoice

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/coder/websocket"
)

func TestOfficialAndModel(t *testing.T) {
	if !Official("https://api.openai.com/v1") || !Official("") || Official("https://api.groq.com/openai/v1") {
		t.Fatal("official host mismatch")
	}
	if SpeechModel("gpt-4o-mini-tts") != DefaultModel || SpeechModel("tts-1") != DefaultModel {
		t.Fatal("retired speech model should move to realtime")
	}
	if SpeechModel("gpt-realtime-2.1") != "gpt-realtime-2.1" {
		t.Fatal("realtime model should stay")
	}
	if Voice("nova") != "coral" || Voice("onyx") != "ash" || Voice("fable") != "verse" || Voice("") != "alloy" {
		t.Fatal("voice map")
	}
}

func TestSpeakCollectsRealtimeWAV(t *testing.T) {
	pcm := make([]byte, 64)
	for i := range pcm {
		pcm[i] = byte(i)
	}
	var sawText, sawVoice, sawModel string
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/realtime" {
			http.NotFound(w, r)
			return
		}
		sawModel = r.URL.Query().Get("model")
		if r.Header.Get("Authorization") != "Bearer k" {
			http.Error(w, "auth", http.StatusUnauthorized)
			return
		}
		conn, err := websocket.Accept(w, r, nil)
		if err != nil {
			return
		}
		defer conn.CloseNow()
		ctx := r.Context()
		_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"session.created"}`))
		for {
			_, msg, err := conn.Read(ctx)
			if err != nil {
				return
			}
			var ev map[string]any
			_ = json.Unmarshal(msg, &ev)
			switch ev["type"] {
			case "session.update":
				session, _ := ev["session"].(map[string]any)
				audio, _ := session["audio"].(map[string]any)
				output, _ := audio["output"].(map[string]any)
				sawVoice, _ = output["voice"].(string)
			case "conversation.item.create":
				item, _ := ev["item"].(map[string]any)
				content, _ := item["content"].([]any)
				if len(content) > 0 {
					part, _ := content[0].(map[string]any)
					sawText, _ = part["text"].(string)
				}
			case "response.create":
				delta, _ := json.Marshal(map[string]any{
					"type":  "response.output_audio.delta",
					"delta": base64.StdEncoding.EncodeToString(pcm),
				})
				_ = conn.Write(ctx, websocket.MessageText, delta)
				_ = conn.Write(ctx, websocket.MessageText, []byte(`{"type":"response.done","response":{"status":"completed"}}`))
				return
			}
		}
	}))
	defer srv.Close()

	wav, ctype, err := Speak(context.Background(), Request{
		Endpoint: srv.URL,
		Key:      "k",
		Model:    "gpt-4o-mini-tts",
		Voice:    "nova",
		Text:     "hello",
	})
	if err != nil {
		t.Fatal(err)
	}
	if ctype != "audio/wav" || !strings.HasPrefix(string(wav), "RIFF") || len(wav) != 44+len(pcm) {
		t.Fatalf("wav %s %d", ctype, len(wav))
	}
	if sawModel != DefaultModel || sawVoice != "coral" || sawText != "hello" {
		t.Fatalf("model %q voice %q text %q", sawModel, sawVoice, sawText)
	}
}
