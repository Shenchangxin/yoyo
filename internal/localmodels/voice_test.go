package localmodels

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Shenchangxin/yoyo/internal/localkit"
)

func TestVoiceArgumentsMatchLinger(t *testing.T) {
	download := strings.Join(voiceArgs("speech", "/base", voiceAction{Name: "download", Model: "sensevoice-small", IncludeGPU: true}), " ")
	if download != "-P -s -m localmodels speech download sensevoice-small --base-dir /base --include-gpu-engine --jsonl" {
		t.Fatalf("download %s", download)
	}
	useGPU := false
	load := strings.Join(voiceArgs("speech", "/base", voiceAction{Name: "load", Model: "sensevoice-small", UseGPU: &useGPU}), " ")
	if load != "-P -s -m localmodels speech load sensevoice-small --base-dir /base --use-gpu false --jsonl" {
		t.Fatalf("load %s", load)
	}
	unload := strings.Join(voiceArgs("tts", "/base", voiceAction{Name: "unload"}), " ")
	if unload != "-P -s -m localmodels tts unload --base-dir /base --json" {
		t.Fatalf("unload %s", unload)
	}
	status := strings.Join(voiceArgs("tts", "/base", voiceAction{Name: "status"}), " ")
	if status != "-P -s -m localmodels tts status --base-dir /base --json" {
		t.Fatalf("status %s", status)
	}
}

func TestParseVoiceStatusReadsSpeechAndTts(t *testing.T) {
	raw := []byte("log line\n" + `{
		"schema":"localmodels.speech-status/v1",
		"tool_version":"0.2.0",
		"config":{"model_id":"sensevoice-small"},
		"runtime":{"state":"loaded","base_url":"http://127.0.0.1:9","key_file":"C:/secrets/speech.key","active_model":"sensevoice-small"},
		"models":[{
			"id":"sensevoice-small","name":"SenseVoice Small","engine":"sherpa-onnx",
			"languages":["zh","en"],"quality_rating":"fast-cjk","state":"loaded","gpu_supported":false,
			"disk_size_bytes":240,"ram_estimate_bytes":600
		}]
	}`)
	view, endpoint, key, err := ParseVoiceStatus("speech", raw)
	if err != nil {
		t.Fatal(err)
	}
	if !view.Available || view.ActiveModel != "sensevoice-small" || endpoint != "http://127.0.0.1:9" || key != "C:/secrets/speech.key" {
		t.Fatalf("speech %+v %s %s", view, endpoint, key)
	}
	if view.Models[0].Engine != "sherpa-onnx" || view.Models[0].Quality != "fast-cjk" || len(view.Models[0].Languages) != 2 {
		t.Fatalf("model %+v", view.Models[0])
	}
	if _, _, _, err := ParseVoiceStatus("tts", raw); err == nil {
		t.Fatal("tts must reject a speech document")
	}
	tts := []byte(`{
		"schema":"localmodels.tts-status/v1",
		"models":[{
			"id":"kokoro","name":"Kokoro","engine":"sherpa-onnx","state":"idle",
			"default_voice":"zf_xiaobei","voices":[{"id":"zf_xiaobei","name":"Xiaobei","language":"zh"}]
		}]
	}`)
	view, _, _, err = ParseVoiceStatus("tts", tts)
	if err != nil || view.Models[0].DefaultVoice != "zf_xiaobei" || view.Models[0].Voices[0].Name != "Xiaobei" {
		t.Fatalf("tts %+v %v", view, err)
	}
}

func TestVoiceTranscribeAndSpeakUseTheSidecar(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "speech.key")
	if err := os.WriteFile(keyPath, []byte("local-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotAuth, gotModel, gotVoice, gotInput string
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v1/audio/transcriptions":
			if err := r.ParseMultipartForm(1 << 20); err != nil {
				t.Error(err)
			}
			gotModel = r.FormValue("model")
			_, _ = io.WriteString(w, `{"text":"你好","language":"zh","model":"sensevoice-small"}`)
		case "/v1/audio/speech":
			var body struct {
				Model string `json:"model"`
				Voice string `json:"voice"`
				Input string `json:"input"`
			}
			if json.NewDecoder(r.Body).Decode(&body) != nil {
				t.Error("body")
			}
			gotModel, gotVoice, gotInput = body.Model, body.Voice, body.Input
			w.Header().Set("Content-Type", "audio/wav")
			_, _ = w.Write([]byte("RIFFwav"))
		default:
			http.NotFound(w, r)
		}
	}))
	defer sidecar.Close()
	root := t.TempDir()
	lib := OpenWith(root, scriptRunner{fn: func(args []string) (int, string) {
		if contains(args, "speech") && contains(args, "status") {
			doc, _ := json.Marshal(map[string]any{
				"schema": speechStatusSchema,
				"runtime": map[string]any{
					"state": "loaded", "base_url": sidecar.URL, "key_file": keyPath, "active_model": "sensevoice-small",
				},
				"models": []any{map[string]any{
					"id": "sensevoice-small", "name": "SenseVoice", "engine": "sherpa-onnx", "state": "loaded",
				}},
			})
			return 0, string(doc)
		}
		if contains(args, "tts") && contains(args, "status") {
			doc, _ := json.Marshal(map[string]any{
				"schema": ttsStatusSchema,
				"runtime": map[string]any{
					"state": "loaded", "base_url": sidecar.URL, "key_file": keyPath, "active_model": "kokoro",
				},
				"models": []any{map[string]any{
					"id": "kokoro", "name": "Kokoro", "engine": "sherpa-onnx", "state": "loaded",
					"voices": []any{map[string]any{"id": "zf_xiaobei", "name": "Xiaobei"}},
				}},
			})
			return 0, string(doc)
		}
		return 0, ""
	}}, nil)
	defer lib.Close()
	lib.tool = localkit.Tool{Python: "python", ModuleDir: root}
	heard, err := lib.Transcribe(context.Background(), "sensevoice-small", "zh", base64.StdEncoding.EncodeToString([]byte("RIFF")))
	if err != nil || heard.Text != "你好" || heard.Language != "zh" || gotAuth != "Bearer local-token" || gotModel != "sensevoice-small" {
		t.Fatalf("heard %+v %v auth %s model %s", heard, err, gotAuth, gotModel)
	}
	spoken, err := lib.Speak(context.Background(), "kokoro", "zf_xiaobei", "你好")
	if err != nil || spoken.ContentType != "audio/wav" || gotVoice != "zf_xiaobei" || gotInput != "你好" {
		t.Fatalf("spoken %+v %v voice %s input %s", spoken, err, gotVoice, gotInput)
	}
	audio, err := base64.StdEncoding.DecodeString(spoken.AudioBase64)
	if err != nil || string(audio) != "RIFFwav" {
		t.Fatalf("audio %q %v", audio, err)
	}
	if _, err := lib.Transcribe(context.Background(), "missing-model", "", base64.StdEncoding.EncodeToString([]byte("RIFF"))); err == nil || !strings.Contains(err.Error(), codeVoiceNotRunning) {
		t.Fatalf("idle model %v", err)
	}
}

func TestVoiceNoteReadsSpeechProgress(t *testing.T) {
	lib := Open(t.TempDir())
	defer lib.Close()
	lib.speech.mu.Lock()
	lib.speech.view.Models = []VoiceModel{{ID: "sensevoice-small", Name: "SenseVoice", State: "absent"}}
	lib.speech.mu.Unlock()
	lib.speech.note("sensevoice-small", `{"schema":"localmodels.speech-event/v1","event":"progress","model":"sensevoice-small","step":"download","done_bytes":500,"total_bytes":1000,"bytes_per_second":250,"source":"modelscope"}`)
	model := lib.speech.snapshot().Models[0]
	if model.State != "downloading" || model.DoneBytes != 500 || model.TotalBytes != 1000 || model.BytesPerSecond != 250 || model.Source != "modelscope" || model.Progress != 0.5 {
		t.Fatalf("%+v", model)
	}
}
