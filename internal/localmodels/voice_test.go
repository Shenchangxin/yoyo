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
	voices := strings.Join(voiceArgs("tts", "/base", voiceAction{Name: "voices", Model: "kokoro"}), " ")
	if voices != "-P -s -m localmodels tts voices --base-dir /base --model kokoro --json" {
		t.Fatalf("voices %s", voices)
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
	withRuntime := []byte(`{
		"schema":"localmodels.tts-status/v1",
		"runtime":{"state":"loaded","default_voice":"zf_xiaoyi","active_model":"kokoro","base_url":"http://127.0.0.1:9","key_file":"C:/secrets/tts.key"},
		"models":[{"id":"kokoro","name":"Kokoro","engine":"sherpa-onnx","state":"loaded"}]
	}`)
	view, _, _, err = ParseVoiceStatus("tts", withRuntime)
	if err != nil || view.Models[0].DefaultVoice != "zf_xiaoyi" {
		t.Fatalf("runtime voice %+v %v", view, err)
	}
}

func TestVoiceTranscribeAndSpeakUseTheSidecar(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "speech.key")
	if err := os.WriteFile(keyPath, []byte("local-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotAuth, gotFinal, gotModel, gotVoice, gotInput string
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotAuth = r.Header.Get("Authorization")
		switch r.URL.Path {
		case "/v1/audio/transcriptions":
			gotFinal = r.Header.Get("X-Linger-ASR-Final")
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
	if err != nil || heard.Text != "你好" || heard.Language != "zh" || gotAuth != "Bearer local-token" || gotFinal != "1" || gotModel != "sensevoice-small" {
		t.Fatalf("heard %+v %v auth %s final %s model %s", heard, err, gotAuth, gotFinal, gotModel)
	}
	spoken, err := lib.Speak(context.Background(), "kokoro", "zf_xiaobei", "你好")
	if err != nil || spoken.ContentType != "audio/wav" || gotVoice != "zf_xiaobei" || gotInput != "你好。" {
		t.Fatalf("spoken %+v %v voice %s input %s", spoken, err, gotVoice, gotInput)
	}
	audio, err := base64.StdEncoding.DecodeString(spoken.AudioBase64)
	if err != nil || string(audio) != "RIFFwav" {
		t.Fatalf("audio %q %v", audio, err)
	}
	if _, err := lib.Speak(context.Background(), "kokoro", "", "你好"); err != nil || gotVoice != "zf_xiaobei" {
		t.Fatalf("default voice %s %v", gotVoice, err)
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

func TestSplitSpeakBreaksLongChinese(t *testing.T) {
	if len(splitSpeak("你好")) != 1 {
		t.Fatal("short line should stay one chunk")
	}
	parts := splitSpeak(strings.Repeat("你", 100))
	if len(parts) < 2 {
		t.Fatalf("chunks %d", len(parts))
	}
	for _, part := range parts {
		if speechWeight(part) > speakPackWeight+4 {
			t.Fatalf("chunk too heavy: %v", speechWeight(part))
		}
	}
	clause := splitSpeak(strings.Repeat("你", 30) + "，" + strings.Repeat("你", 30))
	if len(clause) < 2 {
		t.Fatalf("clause chunks %d", len(clause))
	}
}

func TestJoinWavKeepsBothClips(t *testing.T) {
	one := writeWav(1, 1, 24000, 16, []byte{1, 0, 2, 0})
	two := writeWav(1, 1, 24000, 16, []byte{3, 0, 4, 0})
	joined, ok := joinWav([][]byte{one, two})
	if !ok {
		t.Fatal("join")
	}
	_, _, _, _, data, ok := readWav(joined)
	if !ok || string(data) != string([]byte{1, 0, 2, 0, 3, 0, 4, 0}) {
		t.Fatalf("data %v %q", ok, data)
	}
}

func TestSpeechPayloadReadsJSONAudio(t *testing.T) {
	raw := []byte(`{"audio":"` + base64.StdEncoding.EncodeToString([]byte("RIFFwav")) + `"}`)
	audio, contentType, err := speechPayload("application/json", raw)
	if err != nil || string(audio) != "RIFFwav" || contentType != "audio/wav" {
		t.Fatalf("%q %s %v", audio, contentType, err)
	}
}

func TestTtsVoicesFillWhenStatusOmitsThem(t *testing.T) {
	root := t.TempDir()
	lib := OpenWith(root, scriptRunner{fn: func(args []string) (int, string) {
		if contains(args, "voices") {
			return 0, `{"schema":"localmodels.tts-voices/v1","ok":true,"voices":[{"id":"zf_xiaoyi","name":"Xiaoyi","language":"zh"}]}`
		}
		doc, _ := json.Marshal(map[string]any{
			"schema": ttsStatusSchema,
			"runtime": map[string]any{
				"state": "loaded", "base_url": "http://127.0.0.1:9", "key_file": filepath.Join(root, "missing.key"), "active_model": "kokoro",
			},
			"models": []any{map[string]any{
				"id": "kokoro", "name": "Kokoro", "engine": "sherpa-onnx", "state": "loaded",
			}},
		})
		return 0, string(doc)
	}}, nil)
	defer lib.Close()
	lib.tool = localkit.Tool{Python: "python", ModuleDir: root}
	view, err := lib.VoiceStatus(context.Background(), "tts", true)
	if err != nil || len(view.Models) != 1 || len(view.Models[0].Voices) != 1 || view.Models[0].Voices[0].ID != "zf_xiaoyi" || view.Models[0].DefaultVoice != "zf_xiaoyi" {
		t.Fatalf("%+v %v", view, err)
	}
}

func TestSpeakSplitsLongText(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "tts.key")
	if err := os.WriteFile(keyPath, []byte("local-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var calls int
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/v1/audio/speech" {
			http.NotFound(w, r)
			return
		}
		calls++
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write(writeWav(1, 1, 24000, 16, []byte{1, 0}))
	}))
	defer sidecar.Close()
	root := t.TempDir()
	lib := OpenWith(root, scriptRunner{fn: func(args []string) (int, string) {
		doc, _ := json.Marshal(map[string]any{
			"schema": ttsStatusSchema,
			"runtime": map[string]any{
				"state": "loaded", "base_url": sidecar.URL, "key_file": keyPath, "active_model": "kokoro",
			},
			"models": []any{map[string]any{
				"id": "kokoro", "name": "Kokoro", "engine": "sherpa-onnx", "state": "loaded",
				"default_voice": "zf_xiaobei",
			}},
		})
		return 0, string(doc)
	}}, nil)
	defer lib.Close()
	lib.tool = localkit.Tool{Python: "python", ModuleDir: root}
	spoken, err := lib.Speak(context.Background(), "kokoro", "zf_xiaobei", strings.Repeat("你", 100))
	if err != nil || calls < 2 {
		t.Fatalf("calls %d err %v", calls, err)
	}
	audio, err := base64.StdEncoding.DecodeString(spoken.AudioBase64)
	if err != nil {
		t.Fatal(err)
	}
	_, _, _, _, data, ok := readWav(audio)
	ones := 0
	for i := 0; i+1 < len(data); i += 2 {
		if data[i] == 1 && data[i+1] == 0 {
			ones++
		}
	}
	if !ok || ones != calls || len(data) <= calls*2 {
		t.Fatalf("pcm %d ones %d calls %d ok %v", len(data), ones, calls, ok)
	}
}

func TestChosenVoiceIsRemembered(t *testing.T) {
	keyPath := filepath.Join(t.TempDir(), "tts.key")
	if err := os.WriteFile(keyPath, []byte("local-token\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var gotVoice string
	sidecar := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Voice string `json:"voice"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		gotVoice = body.Voice
		w.Header().Set("Content-Type", "audio/wav")
		_, _ = w.Write([]byte("RIFFwav"))
	}))
	defer sidecar.Close()
	doc, _ := json.Marshal(map[string]any{
		"schema": ttsStatusSchema,
		"runtime": map[string]any{
			"state": "loaded", "base_url": sidecar.URL, "key_file": keyPath, "active_model": "kokoro",
		},
		"models": []any{map[string]any{
			"id": "kokoro", "name": "Kokoro", "engine": "sherpa-onnx", "state": "loaded",
			"default_voice": "zf_xiaobei",
			"voices": []any{
				map[string]any{"id": "zf_xiaobei", "name": "Xiaobei"},
				map[string]any{"id": "zf_xiaoyi", "name": "Xiaoyi"},
			},
		}},
	})
	runner := scriptRunner{fn: func(args []string) (int, string) {
		if contains(args, "tts") && contains(args, "status") {
			return 0, string(doc)
		}
		return 0, ""
	}}
	root := t.TempDir()
	open := func() *Library {
		lib := OpenWith(root, runner, nil)
		lib.tool = localkit.Tool{Python: "python", ModuleDir: root}
		return lib
	}
	lib := open()
	defer lib.Close()
	if _, err := lib.VoiceStatus(context.Background(), "tts", true); err != nil {
		t.Fatal(err)
	}
	view, err := lib.UseVoice("kokoro", "zf_xiaoyi")
	if err != nil || len(view.Models) != 1 || view.Models[0].DefaultVoice != "zf_xiaoyi" {
		t.Fatalf("choose %+v %v", view.Models, err)
	}
	if _, err := lib.UseVoice("kokoro", "missing"); err == nil {
		t.Fatal("unknown voice was kept")
	}
	if _, err := lib.Speak(context.Background(), "kokoro", "", "你好"); err != nil || gotVoice != "zf_xiaoyi" {
		t.Fatalf("speak voice %s %v", gotVoice, err)
	}
	lib.Close()
	again := open()
	defer again.Close()
	view, err = again.VoiceStatus(context.Background(), "tts", true)
	if err != nil || len(view.Models) != 1 || view.Models[0].DefaultVoice != "zf_xiaoyi" {
		t.Fatalf("reopen %+v %v", view.Models, err)
	}
}

func TestWithPauseFinishesTheLastWord(t *testing.T) {
	if got := withPause("你好"); got != "你好。" {
		t.Fatalf("bare %q", got)
	}
	if got := withPause("你好，"); got != "你好。" {
		t.Fatalf("comma %q", got)
	}
	if got := withPause("你好。"); got != "你好。" {
		t.Fatalf("period %q", got)
	}
}
