package localmodels

import (
	"bytes"
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"
)

const (
	speechStatusSchema = "localmodels.speech-status/v1"
	ttsStatusSchema    = "localmodels.tts-status/v1"
	ttsVoicesSchema    = "localmodels.tts-voices/v1"
	speechEventSchema  = "localmodels.speech-event/v1"
	ttsEventSchema     = "localmodels.tts-event/v1"
	// speakChunkWeight 是一块音频的硬上限，跟 Linger 的十几秒预算一样。中文一个字按 3.5 计。
	speakChunkWeight = 300.0
	// speakPackWeight 是实际交给模型的一块。Kokoro 一类整句合成，句子一长就会从中间丢字，所以按短句来切。
	speakPackWeight = 140.0

	codeSpeechUnsupported = "SPEECH_UNSUPPORTED"
	codeTtsUnsupported    = "TTS_UNSUPPORTED"
	codeVoiceNotRunning   = "VOICE_NOT_RUNNING"
	codeVoiceUnknown      = "VOICE_UNKNOWN"
	codeAudioTooLarge     = "AUDIO_TOO_LARGE"

	maxVoiceAudioBytes = 8 << 20
	maxVoiceTextRunes  = 2000
)

var (
	voiceStates    = map[string]bool{"absent": true, "downloading": true, "idle": true, "loading": true, "loaded": true, "failed": true}
	voiceQuality   = map[string]bool{"fast-cjk": true, "high-multilingual": true}
	voiceIDPattern = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._:-]{0,199}$`)
	voiceClient    = &http.Client{
		Timeout: 90 * time.Second,
		Transport: &http.Transport{
			Proxy: nil,
		},
		CheckRedirect: func(req *http.Request, via []*http.Request) error {
			if _, ok := loopbackURL(req.URL.String()); !ok || len(via) > 2 {
				return errors.New("voice sidecar redirect left loopback")
			}
			return nil
		},
	}
)

// VoiceView 是听写或朗读目录的一份快照。钥匙和 sidecar 地址不在这里。
type VoiceView struct {
	Rev          int64        `json:"rev,omitempty"`
	Kind         string       `json:"kind"`
	Available    bool         `json:"available"`
	Reason       string       `json:"reason,omitempty"`
	Detail       string       `json:"detail,omitempty"`
	ToolVersion  string       `json:"tool_version,omitempty"`
	ActiveModel  string       `json:"active_model,omitempty"`
	RuntimeState string       `json:"runtime_state,omitempty"`
	Models       []VoiceModel `json:"models"`
}

// VoiceModel 是目录里的一颗听写或朗读模型。
type VoiceModel struct {
	ID             string        `json:"id"`
	Name           string        `json:"name"`
	Engine         string        `json:"engine,omitempty"`
	Languages      []string      `json:"languages,omitempty"`
	Quality        string        `json:"quality,omitempty"`
	DiskBytes      uint64        `json:"disk_bytes,omitempty"`
	RAMBytes       uint64        `json:"ram_bytes,omitempty"`
	VRAMBytes      uint64        `json:"vram_bytes,omitempty"`
	GPUSupported   bool          `json:"gpu_supported,omitempty"`
	State          string        `json:"state"`
	Active         bool          `json:"active,omitempty"`
	DefaultVoice   string        `json:"default_voice,omitempty"`
	Voices         []VoiceOption `json:"voices,omitempty"`
	Progress       float64       `json:"progress,omitempty"`
	DoneBytes      int64         `json:"done_bytes,omitempty"`
	TotalBytes     int64         `json:"total_bytes,omitempty"`
	BytesPerSecond int64         `json:"bytes_per_second,omitempty"`
	Phase          string        `json:"phase,omitempty"`
	Source         string        `json:"source,omitempty"`
	ErrorCode      string        `json:"error_code,omitempty"`
	ErrorDetail    string        `json:"error_detail,omitempty"`
}

// VoiceOption 是一颗朗读模型里的一个音色。
type VoiceOption struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Language string `json:"language,omitempty"`
}

// Transcript 是听写 sidecar 返回的文字。
type Transcript struct {
	Text     string `json:"text"`
	Language string `json:"language,omitempty"`
	Model    string `json:"model,omitempty"`
}

// Spoken 是朗读 sidecar 返回的音频。AudioBase64 是 wav 或 pcm。
type Spoken struct {
	AudioBase64 string `json:"audio_base64"`
	ContentType string `json:"content_type"`
	Model       string `json:"model,omitempty"`
	Voice       string `json:"voice,omitempty"`
}

type voiceAction struct {
	Name       string
	Model      string
	UseGPU     *bool
	IncludeGPU bool
	Voice      string
}

type lane struct {
	lib      *Library
	kind     string
	mu       sync.Mutex
	view     VoiceView
	jobs     map[string]*running
	overlays map[string]overlay
	endpoint string
	keyFile  string
	rev      int64
	// voices 记下 tts voices 拉回来的音色。status 不带音色时不再每次再问一遍。
	voices map[string][]VoiceOption
}

func newLane(lib *Library, kind string) *lane {
	return &lane{
		lib: lib, kind: kind,
		jobs: map[string]*running{}, overlays: map[string]overlay{},
		voices: map[string][]VoiceOption{},
		view:   VoiceView{Kind: kind, Models: []VoiceModel{}},
	}
}

func (n *lane) busy() bool {
	if n == nil {
		return false
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	return len(n.jobs) > 0
}

func (n *lane) cancelJobs() {
	if n == nil {
		return
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, job := range n.jobs {
		job.cancel()
	}
}

// voiceArgs 拼出与 Linger speechActionArgsForBaseDir / ttsActionArgsForBaseDir 相同的命令行。
func voiceArgs(kind, base string, action voiceAction) []string {
	args := []string{"-P", "-s", "-m", "localmodels", kind}
	switch action.Name {
	case "download":
		args = append(args, "download", action.Model, "--base-dir", base)
		if action.IncludeGPU {
			args = append(args, "--include-gpu-engine")
		}
		return append(args, "--jsonl")
	case "load":
		args = append(args, "load", action.Model, "--base-dir", base)
		if action.UseGPU != nil {
			args = append(args, "--use-gpu", strconv.FormatBool(*action.UseGPU))
		}
		return append(args, "--jsonl")
	case "cancel", "remove":
		return append(args, action.Name, action.Model, "--base-dir", base, "--json")
	case "unload":
		return append(args, "unload", "--base-dir", base, "--json")
	case "voices":
		return append(args, "voices", "--base-dir", base, "--model", action.Model, "--json")
	default:
		return append(args, "status", "--base-dir", base, "--json")
	}
}

func (l *Library) lane(kind string) (*lane, error) {
	if l == nil {
		return nil, errors.New("local models are closed")
	}
	switch kind {
	case "speech":
		return l.speech, nil
	case "tts":
		return l.tts, nil
	default:
		return nil, fmt.Errorf("%s", CodeModelUnknown)
	}
}

// VoiceStatus 返回听写或朗读目录。refresh 为真时再跑一次 status。失败留在快照里，不让设置页整页报错。
func (l *Library) VoiceStatus(ctx context.Context, kind string, refresh bool) (VoiceView, error) {
	n, err := l.lane(kind)
	if err != nil {
		return VoiceView{}, err
	}
	if refresh {
		_ = n.refresh(ctx)
	}
	return n.snapshot(), nil
}

// VoiceDownload 开始下载一颗听写或朗读模型。
func (l *Library) VoiceDownload(ctx context.Context, kind, id string) (VoiceView, error) {
	n, err := l.lane(kind)
	if err != nil {
		return VoiceView{}, err
	}
	return n.start(ctx, voiceAction{Name: "download", Model: id}, "downloading")
}

// VoiceLoad 开始加载。同一条语音链路一次只留一颗模型在跑。
func (l *Library) VoiceLoad(ctx context.Context, kind, id string) (VoiceView, error) {
	n, err := l.lane(kind)
	if err != nil {
		return VoiceView{}, err
	}
	return n.start(ctx, voiceAction{Name: "load", Model: id}, "loading")
}

// VoiceUnload 卸下这条链路正在跑的模型。
func (l *Library) VoiceUnload(ctx context.Context, kind, id string) (VoiceView, error) {
	n, err := l.lane(kind)
	if err != nil {
		return VoiceView{}, err
	}
	if err := n.direct(ctx, voiceAction{Name: "unload", Model: id}); err != nil {
		return n.snapshot(), err
	}
	return n.snapshot(), nil
}

// VoiceRemove 删除已下载的权重。
func (l *Library) VoiceRemove(ctx context.Context, kind, id string) (VoiceView, error) {
	n, err := l.lane(kind)
	if err != nil {
		return VoiceView{}, err
	}
	if err := n.direct(ctx, voiceAction{Name: "remove", Model: id}); err != nil {
		return n.snapshot(), err
	}
	return n.snapshot(), nil
}

// VoiceCancel 停掉这颗模型正在进行的下载或加载。
func (l *Library) VoiceCancel(kind, id string) (VoiceView, error) {
	n, err := l.lane(kind)
	if err != nil {
		return VoiceView{}, err
	}
	return n.cancel(id), nil
}

// Transcribe 把 16 kHz 单声道 wav 交给已经启动的听写 sidecar。没有启动时不自行拉起。
func (l *Library) Transcribe(ctx context.Context, modelID, language, audioB64 string) (Transcript, error) {
	if l == nil || l.speech == nil {
		return Transcript{}, errors.New("local models are closed")
	}
	return l.speech.transcribe(ctx, modelID, language, audioB64)
}

// Speak 把文字交给已经启动的朗读 sidecar，返回音频。没有启动时不自行拉起。
func (l *Library) Speak(ctx context.Context, modelID, voice, text string) (Spoken, error) {
	return l.SpeakWith(ctx, modelID, voice, text, "")
}

// SpeakWith 和 Speak 一样，instructions 非空时一并交给认得语气的 sidecar。
func (l *Library) SpeakWith(ctx context.Context, modelID, voice, text, instructions string) (Spoken, error) {
	if l == nil || l.tts == nil {
		return Spoken{}, errors.New("local models are closed")
	}
	return l.tts.speak(ctx, modelID, voice, text, instructions)
}

func (n *lane) start(ctx context.Context, action voiceAction, state string) (VoiceView, error) {
	if !ValidModelID(action.Model) {
		return n.snapshot(), fmt.Errorf("%s", CodeModelUnknown)
	}
	if err := ctx.Err(); err != nil {
		return n.snapshot(), err
	}
	if !n.lib.toolReady() {
		return n.snapshot(), fmt.Errorf("%s", CodeToolNotInstalled)
	}
	if n.lib.closedNow() {
		return n.snapshot(), errors.New("local models are closed")
	}
	useGPU, include := n.device(action.Model)
	action.UseGPU = useGPU
	action.IncludeGPU = include && action.Name == "download"
	n.mu.Lock()
	if len(n.jobs) > 0 {
		n.mu.Unlock()
		return n.snapshot(), errors.New("JOB_RUNNING")
	}
	jobCtx, cancel := context.WithCancel(context.Background())
	n.jobs[action.Model] = &running{cancel: cancel}
	n.overlays[action.Model] = overlay{state: state}
	n.mu.Unlock()
	n.lib.wg.Add(1)
	go n.job(jobCtx, action)
	return n.snapshot(), nil
}

func (n *lane) job(ctx context.Context, action voiceAction) {
	defer n.lib.wg.Done()
	defer func() {
		n.mu.Lock()
		delete(n.jobs, action.Model)
		n.mu.Unlock()
	}()
	if action.Name == "load" {
		n.unloadSidecar(ctx, action.Model)
	}
	tries := 1
	if action.Name == "download" {
		tries = 3
	}
	var out string
	var code int
	var err error
	for try := 0; try < tries; try++ {
		if ctx.Err() != nil {
			break
		}
		out, code, err = n.lib.runVoice(ctx, n.kind, n.command(action), func(line string) {
			n.note(action.Model, line)
		})
		if ctx.Err() != nil || (err == nil && code == 0) || !transientDownload(err) {
			break
		}
		n.mu.Lock()
		cur := n.overlays[action.Model]
		cur.state = "downloading"
		cur.code = ""
		cur.detail = "连接中断，正在从已下载的部分继续"
		n.overlays[action.Model] = cur
		n.mu.Unlock()
		select {
		case <-ctx.Done():
		case <-time.After(2 * time.Second):
		}
	}
	if ctx.Err() != nil {
		n.finish(action.Model, "failed", "CANCELLED", "cancelled")
		return
	}
	if err != nil || code != 0 {
		if voiceUnsupported(out, err) {
			n.markUnavailable(unsupportedCode(n.kind), clip(errText(err, out), 400))
		}
		reason, detail := classifyDownloadError(err)
		if voiceUnsupported(out, err) {
			reason = unsupportedCode(n.kind)
		}
		n.finish(action.Model, "failed", reason, detail)
		probe, cancel := context.WithTimeout(context.Background(), 25*time.Second)
		defer cancel()
		_ = n.refresh(probe)
		return
	}
	if action.Name == "load" {
		n.finishLoad(ctx, action.Model)
		return
	}
	n.clear(action.Model)
	probe, cancel := context.WithTimeout(context.Background(), 25*time.Second)
	defer cancel()
	_ = n.refresh(probe)
}

func (n *lane) finishLoad(ctx context.Context, id string) {
	deadline := time.Now().Add(30 * time.Second)
	for {
		if ctx.Err() != nil {
			n.finish(id, "failed", "CANCELLED", "cancelled")
			return
		}
		refreshCtx, cancel := context.WithTimeout(ctx, 20*time.Second)
		_ = n.refresh(refreshCtx)
		cancel()
		switch n.diskState(id) {
		case "loaded":
			n.clear(id)
			return
		case "failed":
			n.clear(id)
			return
		}
		if time.Now().After(deadline) {
			n.clear(id)
			return
		}
		timer := time.NewTimer(400 * time.Millisecond)
		select {
		case <-ctx.Done():
			timer.Stop()
			n.finish(id, "failed", "CANCELLED", "cancelled")
			return
		case <-timer.C:
		}
	}
}

func (n *lane) unloadSidecar(ctx context.Context, id string) {
	// 健康检查失败时目录仍是 loaded。重试要先卸掉还在跑的 sidecar，不能只看别的模型。
	if !n.otherActive(id) && n.diskState(id) != "loaded" {
		return
	}
	_, _, _ = n.lib.runVoice(ctx, n.kind, n.command(voiceAction{Name: "unload"}), nil)
	n.mu.Lock()
	n.endpoint = ""
	n.keyFile = ""
	n.mu.Unlock()
}

func (n *lane) otherActive(id string) bool {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, model := range n.view.Models {
		if model.ID != id && (model.State == "loaded" || model.State == "loading") {
			return true
		}
	}
	for other, over := range n.overlays {
		if other != id && (over.state == "loaded" || over.state == "loading") {
			return true
		}
	}
	return false
}

func (n *lane) direct(ctx context.Context, action voiceAction) error {
	if action.Name != "unload" && !ValidModelID(action.Model) {
		return fmt.Errorf("%s", CodeModelUnknown)
	}
	if !n.lib.toolReady() {
		return fmt.Errorf("%s", CodeToolNotInstalled)
	}
	out, code, err := n.lib.runVoice(ctx, n.kind, n.command(action), nil)
	if err != nil || code != 0 {
		if voiceUnsupported(out, err) {
			return fmt.Errorf("%s", unsupportedCode(n.kind))
		}
		if err != nil {
			return err
		}
		return fmt.Errorf("%s", CodeToolFailed)
	}
	n.mu.Lock()
	if action.Name == "unload" {
		n.endpoint = ""
		n.keyFile = ""
	}
	n.mu.Unlock()
	return n.refresh(ctx)
}

func (n *lane) cancel(id string) VoiceView {
	n.mu.Lock()
	if job := n.jobs[id]; job != nil {
		job.cancel()
	}
	n.mu.Unlock()
	return n.snapshot()
}

func (n *lane) command(action voiceAction) []string {
	return voiceArgs(n.kind, filepath.Join(n.lib.root, "base"), action)
}

func (n *lane) device(id string) (*bool, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	gpu := false
	for _, model := range n.view.Models {
		if model.ID == id {
			gpu = model.GPUSupported
			break
		}
	}
	return boolPtr(gpu), gpu
}

func (n *lane) refresh(ctx context.Context) error {
	if !n.lib.toolReady() {
		n.markUnavailable(CodeToolNotInstalled, "")
		return fmt.Errorf("%s", CodeToolNotInstalled)
	}
	out, code, err := n.lib.runVoice(ctx, n.kind, n.command(voiceAction{Name: "status"}), nil)
	if ctx.Err() != nil {
		return ctx.Err()
	}
	if err != nil || code != 0 {
		reason := CodeToolFailed
		if voiceUnsupported(out, err) {
			reason = unsupportedCode(n.kind)
		}
		n.markUnavailable(reason, clip(errText(err, out), 400))
		return fmt.Errorf("%s", reason)
	}
	view, endpoint, key, err := ParseVoiceStatus(n.kind, []byte(out))
	if err != nil {
		n.markUnavailable(CodeToolFailed, clip(err.Error(), 400))
		return err
	}
	endpoint, ok := loopbackURL(endpoint)
	if !ok {
		endpoint = ""
		key = ""
	}
	if n.kind == "tts" {
		n.attachVoices(ctx, &view)
	}
	n.mu.Lock()
	n.view = view
	n.endpoint = endpoint
	n.keyFile = key
	n.mu.Unlock()
	return nil
}

func (n *lane) markUnavailable(reason, detail string) {
	n.mu.Lock()
	n.view.Available = false
	n.view.Reason = reason
	n.view.Detail = detail
	n.view.Kind = n.kind
	if n.view.Models == nil {
		n.view.Models = []VoiceModel{}
	}
	n.mu.Unlock()
}

func (n *lane) diskState(id string) string {
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, model := range n.view.Models {
		if model.ID == id {
			return model.State
		}
	}
	return ""
}

func (n *lane) finish(id, state, code, detail string) {
	n.mu.Lock()
	n.overlays[id] = overlay{state: state, code: code, detail: detail}
	n.mu.Unlock()
}

func (n *lane) clear(id string) {
	n.mu.Lock()
	delete(n.overlays, id)
	n.mu.Unlock()
}

func (n *lane) snapshot() VoiceView {
	var choices map[string]string
	if n.kind == "tts" && n.lib != nil {
		choices = n.lib.voiceChoices()
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	n.rev++
	view := n.view
	view.Rev = n.rev
	view.Kind = n.kind
	view.Models = append([]VoiceModel(nil), n.view.Models...)
	if view.Models == nil {
		view.Models = []VoiceModel{}
	}
	for i := range view.Models {
		id := view.Models[i].ID
		over, ok := n.overlays[id]
		if !ok {
			continue
		}
		override, drop := maskFailed(view.Models[i].State, over)
		if drop {
			delete(n.overlays, id)
			continue
		}
		if override && over.state != "" {
			view.Models[i].State = over.state
		}
		view.Models[i].Progress = over.progress
		view.Models[i].DoneBytes = over.done
		view.Models[i].TotalBytes = over.total
		view.Models[i].BytesPerSecond = over.rate
		view.Models[i].Phase = over.phase
		view.Models[i].Source = over.source
		if over.code != "" {
			view.Models[i].ErrorCode = over.code
		}
		if over.detail != "" {
			view.Models[i].ErrorDetail = over.detail
		}
	}
	for i := range view.Models {
		voice := choices[view.Models[i].ID]
		if voiceFits(view.Models[i], voice) {
			view.Models[i].DefaultVoice = voice
		}
	}
	return view
}

func (n *lane) note(id, line string) {
	ev, ok := parseVoiceEvent(line, n.eventSchema())
	if !ok {
		return
	}
	model := ev.modelID(id)
	n.mu.Lock()
	cur := n.overlays[model]
	switch ev.Event {
	case "error":
		cur.state = "failed"
		cur.code = clip(strings.TrimSpace(ev.Code), 128)
		cur.detail = clip(strings.TrimSpace(ev.Message), 400)
	case "progress":
		step := strings.TrimSpace(ev.Step)
		switch step {
		case "load", "warm", "prepare", "start":
			cur.state = "loading"
			cur.phase = step
			cur.rate = 0
		case "", "download", "verify":
			cur.state = "downloading"
			if step != "" {
				cur.phase = step
			}
			if step == "verify" {
				cur.rate = 0
			}
		default:
			n.mu.Unlock()
			return
		}
		if ev.TotalBytes > 0 && ev.DoneBytes >= 0 && ev.DoneBytes <= ev.TotalBytes {
			cur.done = int64(ev.DoneBytes)
			cur.total = int64(ev.TotalBytes)
			cur.progress = ev.DoneBytes / ev.TotalBytes
		}
		if ev.BytesPerSecond > 0 && cur.phase == "download" {
			cur.rate = int64(ev.BytesPerSecond)
		}
		if ev.Source != "" {
			cur.source = clip(strings.TrimSpace(ev.Source), 200)
		}
	default:
		n.mu.Unlock()
		return
	}
	n.overlays[model] = cur
	n.mu.Unlock()
}

func (n *lane) eventSchema() string {
	if n.kind == "tts" {
		return ttsEventSchema
	}
	return speechEventSchema
}

func (n *lane) transcribe(ctx context.Context, modelID, language, audioB64 string) (Transcript, error) {
	if !ValidModelID(modelID) {
		return Transcript{}, fmt.Errorf("%s", CodeModelUnknown)
	}
	wav, err := decodeVoiceAudio(audioB64)
	if err != nil {
		return Transcript{}, err
	}
	endpoint, token, err := n.readyEndpoint(ctx, modelID)
	if err != nil {
		return Transcript{}, err
	}
	return postTranscription(ctx, endpoint, token, modelID, language, wav)
}

func (n *lane) speak(ctx context.Context, modelID, voice, text, instructions string) (Spoken, error) {
	if !ValidModelID(modelID) {
		return Spoken{}, fmt.Errorf("%s", CodeModelUnknown)
	}
	text = strings.TrimSpace(text)
	if text == "" || len([]rune(text)) > maxVoiceTextRunes {
		return Spoken{}, fmt.Errorf("%s", codeVoiceUnknown)
	}
	voice = strings.TrimSpace(voice)
	if voice != "" && !validVoiceID(voice) {
		return Spoken{}, fmt.Errorf("%s", codeVoiceUnknown)
	}
	endpoint, token, err := n.readyEndpoint(ctx, modelID)
	if err != nil {
		return Spoken{}, err
	}
	if voice == "" {
		voice = n.pickVoice(modelID)
	}
	parts := splitSpeak(text)
	if len(parts) == 0 {
		return Spoken{}, fmt.Errorf("%s", codeVoiceUnknown)
	}
	clips := make([][]byte, 0, len(parts))
	contentType := "audio/wav"
	for _, part := range parts {
		audio, partType, err := postSpeech(ctx, endpoint, token, modelID, voice, part, instructions)
		if err != nil {
			return Spoken{}, err
		}
		clips = append(clips, audio)
		if partType != "" {
			contentType = partType
		}
	}
	audio := clips[0]
	if len(clips) > 1 {
		joined, ok := joinWav(withSpeakGaps(clips))
		if !ok {
			return Spoken{}, fmt.Errorf("%s", CodeToolFailed)
		}
		audio = joined
		contentType = "audio/wav"
	}
	if len(audio) > maxVoiceAudioBytes {
		return Spoken{}, fmt.Errorf("%s", codeAudioTooLarge)
	}
	return Spoken{
		AudioBase64: base64.StdEncoding.EncodeToString(audio),
		ContentType: contentType,
		Model:       modelID,
		Voice:       voice,
	}, nil
}

func (n *lane) readyEndpoint(ctx context.Context, modelID string) (string, string, error) {
	n.mu.Lock()
	endpoint, keyFile := n.endpoint, n.keyFile
	loaded := false
	for _, model := range n.view.Models {
		if model.ID == modelID && model.State == "loaded" {
			loaded = true
		}
	}
	n.mu.Unlock()
	if !loaded || endpoint == "" || keyFile == "" {
		if err := n.refresh(ctx); err != nil && n.lib.toolReady() {
			return "", "", err
		}
		n.mu.Lock()
		endpoint, keyFile = n.endpoint, n.keyFile
		loaded = false
		for _, model := range n.view.Models {
			if model.ID == modelID && model.State == "loaded" {
				loaded = true
			}
		}
		n.mu.Unlock()
	}
	if !loaded || endpoint == "" {
		return "", "", fmt.Errorf("%s", codeVoiceNotRunning)
	}
	token := readKeyFile(keyFile)
	if token == "" {
		return "", "", fmt.Errorf("%s", codeVoiceNotRunning)
	}
	return endpoint, token, nil
}

func (l *Library) runVoice(ctx context.Context, kind string, args []string, onLine func(string)) (string, int, error) {
	if err := l.acquireTool(ctx); err != nil {
		return "", 0, err
	}
	defer l.releaseTool()
	l.mu.Lock()
	tool := l.tool
	root := l.root
	l.mu.Unlock()
	if tool.Python == "" || tool.ModuleDir == "" {
		return "", 0, fmt.Errorf("%s", CodeToolNotInstalled)
	}
	env := commandEnv(filepath.Join(root, "state"), filepath.Join(root, "tools"), tool.ModuleDir, l.childRegion(), l.regionFile(), ensureNetHook(root))
	env = withPythonPreload(env, ensureVoicePreload(root))
	var buf strings.Builder
	code, err := l.runner.Run(ctx, Command{
		Python: tool.Python,
		Dir:    tool.ModuleDir,
		Args:   args,
		Env:    env,
	}, func(line string) {
		buf.WriteString(line)
		buf.WriteByte('\n')
		if onLine != nil {
			onLine(line)
		}
	})
	_ = kind
	return buf.String(), code, err
}

func (l *Library) closedNow() bool {
	l.mu.Lock()
	defer l.mu.Unlock()
	return l.closed
}

func postTranscription(ctx context.Context, endpoint, token, modelID, language string, wav []byte) (Transcript, error) {
	var body bytes.Buffer
	writer := multipart.NewWriter(&body)
	part, err := writer.CreateFormFile("file", "audio.wav")
	if err != nil {
		return Transcript{}, err
	}
	if _, err := part.Write(wav); err != nil {
		return Transcript{}, err
	}
	_ = writer.WriteField("model", modelID)
	_ = writer.WriteField("response_format", "verbose_json")
	if lang := strings.TrimSpace(language); lang != "" && lang != "auto" {
		_ = writer.WriteField("language", lang)
	}
	if err := writer.Close(); err != nil {
		return Transcript{}, err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/v1/audio/transcriptions", &body)
	if err != nil {
		return Transcript{}, err
	}
	req.Header.Set("Content-Type", writer.FormDataContentType())
	req.Header.Set("Authorization", "Bearer "+token)
	// 会话和设置页交出去的都是整段录音。0.2.10 起 sidecar 用这个头区分最终转写；没有它时 Qwen3 不会做最终重解码。旧 sidecar 会忽略这个头。
	req.Header.Set("X-Linger-ASR-Final", "1")
	resp, err := voiceClient.Do(req)
	if err != nil {
		return Transcript{}, fmt.Errorf("%s", CodeToolFailed)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxVoiceAudioBytes))
	if err != nil {
		return Transcript{}, fmt.Errorf("%s", CodeToolFailed)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return Transcript{}, voiceHTTPError(resp.StatusCode, raw)
	}
	var parsed struct {
		Text     string  `json:"text"`
		Language *string `json:"language"`
		Model    string  `json:"model"`
	}
	if json.Unmarshal(raw, &parsed) != nil {
		return Transcript{}, fmt.Errorf("%s", CodeToolFailed)
	}
	out := Transcript{Text: parsed.Text, Model: first(parsed.Model, modelID)}
	if parsed.Language != nil {
		out.Language = clip(strings.TrimSpace(*parsed.Language), 32)
	}
	return out, nil
}

func postSpeech(ctx context.Context, endpoint, token, modelID, voice, text, instructions string) ([]byte, string, error) {
	payload := map[string]any{"model": modelID, "input": text, "response_format": "wav", "stream": false}
	if voice != "" {
		payload["voice"] = voice
	}
	if instructions = strings.TrimSpace(instructions); instructions != "" {
		payload["instructions"] = instructions
	}
	rawBody, err := json.Marshal(payload)
	if err != nil {
		return nil, "", err
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, endpoint+"/v1/audio/speech", bytes.NewReader(rawBody))
	if err != nil {
		return nil, "", err
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := voiceClient.Do(req)
	if err != nil {
		return nil, "", fmt.Errorf("%s", CodeToolFailed)
	}
	defer resp.Body.Close()
	audio, err := io.ReadAll(io.LimitReader(resp.Body, maxVoiceAudioBytes+1))
	if err != nil {
		return nil, "", fmt.Errorf("%s", CodeToolFailed)
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, "", voiceHTTPError(resp.StatusCode, audio)
	}
	if len(audio) == 0 {
		return nil, "", fmt.Errorf("%s", CodeToolFailed)
	}
	if len(audio) > maxVoiceAudioBytes {
		return nil, "", fmt.Errorf("%s", codeAudioTooLarge)
	}
	contentType := strings.TrimSpace(resp.Header.Get("Content-Type"))
	if i := strings.Index(contentType, ";"); i >= 0 {
		contentType = strings.TrimSpace(contentType[:i])
	}
	return speechPayload(contentType, audio)
}

func voiceHTTPError(status int, raw []byte) error {
	var doc struct {
		Error *struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if json.Unmarshal(raw, &doc) == nil && doc.Error != nil {
		if msg := strings.TrimSpace(doc.Error.Message); msg != "" {
			return fmt.Errorf("%s", clip(msg, 300))
		}
		if code := strings.TrimSpace(doc.Error.Code); code != "" {
			return fmt.Errorf("%s", clip(code, 128))
		}
	}
	if text := strings.TrimSpace(string(raw)); text != "" && len(text) < 300 && !strings.Contains(text, "<") {
		return fmt.Errorf("%s", text)
	}
	return fmt.Errorf("%s", CodeToolFailed)
}

func decodeVoiceAudio(audioB64 string) ([]byte, error) {
	audioB64 = strings.TrimSpace(audioB64)
	if audioB64 == "" || len(audioB64) > maxVoiceAudioBytes*2 {
		return nil, fmt.Errorf("%s", codeAudioTooLarge)
	}
	wav, err := base64.StdEncoding.DecodeString(audioB64)
	if err != nil {
		wav, err = base64.RawStdEncoding.DecodeString(audioB64)
	}
	if err != nil || len(wav) == 0 {
		return nil, fmt.Errorf("%s", CodeToolFailed)
	}
	if len(wav) > maxVoiceAudioBytes {
		return nil, fmt.Errorf("%s", codeAudioTooLarge)
	}
	return wav, nil
}

func loopbackURL(raw string) (string, bool) {
	parsed, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || parsed.Scheme != "http" || parsed.Host == "" || parsed.User != nil {
		return "", false
	}
	host := parsed.Hostname()
	if host != "127.0.0.1" && host != "::1" && host != "localhost" {
		return "", false
	}
	return strings.TrimRight(parsed.String(), "/"), true
}

type voiceEvent struct {
	Schema         string          `json:"schema"`
	Event          string          `json:"event"`
	Model          json.RawMessage `json:"model"`
	Step           string          `json:"step"`
	DoneBytes      float64         `json:"done_bytes"`
	TotalBytes     float64         `json:"total_bytes"`
	BytesPerSecond float64         `json:"bytes_per_second"`
	Source         string          `json:"source"`
	Code           string          `json:"code"`
	Message        string          `json:"message"`
}

func (e voiceEvent) modelID(fallback string) string {
	var id string
	if json.Unmarshal(e.Model, &id) == nil && ValidModelID(id) {
		return id
	}
	var obj struct {
		ID string `json:"id"`
	}
	if json.Unmarshal(e.Model, &obj) == nil && ValidModelID(obj.ID) {
		return obj.ID
	}
	if ValidModelID(fallback) {
		return fallback
	}
	return ""
}

func parseVoiceEvent(line, schema string) (voiceEvent, bool) {
	var ev voiceEvent
	if json.Unmarshal([]byte(strings.TrimSpace(line)), &ev) != nil || ev.Schema != schema {
		return voiceEvent{}, false
	}
	switch ev.Event {
	case "progress", "error", "result":
		return ev, true
	default:
		return voiceEvent{}, false
	}
}

type voiceStatusDoc struct {
	Schema      string `json:"schema"`
	ToolVersion string `json:"tool_version"`
	Config      *struct {
		ModelID *string `json:"model_id"`
	} `json:"config"`
	Runtime *struct {
		State        string  `json:"state"`
		BaseURL      string  `json:"base_url"`
		KeyFile      string  `json:"key_file"`
		ActiveModel  *string `json:"active_model"`
		DefaultVoice *string `json:"default_voice"`
	} `json:"runtime"`
	Models []json.RawMessage `json:"models"`
}

type voiceModelDoc struct {
	ID            string            `json:"id"`
	Name          string            `json:"name"`
	Engine        string            `json:"engine"`
	Languages     []string          `json:"languages"`
	QualityRating string            `json:"quality_rating"`
	DiskBytes     uint64            `json:"disk_size_bytes"`
	VRAMBytes     uint64            `json:"vram_estimate_bytes"`
	RAMBytes      uint64            `json:"ram_estimate_bytes"`
	GPUSupported  bool              `json:"gpu_supported"`
	State         string            `json:"state"`
	Active        bool              `json:"active"`
	DefaultVoice  *string           `json:"default_voice"`
	Voices        []json.RawMessage `json:"voices"`
	Download      *struct {
		Step           string `json:"step"`
		DoneBytes      uint64 `json:"done_bytes"`
		TotalBytes     uint64 `json:"total_bytes"`
		BytesPerSecond uint64 `json:"bytes_per_second"`
		Source         string `json:"source"`
	} `json:"download"`
	Error *struct {
		Code    string `json:"code"`
		Message string `json:"message"`
	} `json:"error"`
}

// ParseVoiceStatus 把 speech status 或 tts status 收成目录。schema 不对时整份拒绝。
// 返回的地址和钥匙文件只给本进程用，不放进 VoiceView。
func ParseVoiceStatus(kind string, raw []byte) (VoiceView, string, string, error) {
	raw = lastJSONObject(raw)
	var doc voiceStatusDoc
	if err := json.Unmarshal(raw, &doc); err != nil {
		return VoiceView{}, "", "", fmt.Errorf("decode voice status: %w", err)
	}
	want := speechStatusSchema
	if kind == "tts" {
		want = ttsStatusSchema
	}
	if doc.Schema != want {
		return VoiceView{}, "", "", fmt.Errorf("voice status schema is %q", doc.Schema)
	}
	view := VoiceView{Kind: kind, Available: true, ToolVersion: clip(strings.TrimSpace(doc.ToolVersion), 64), Models: []VoiceModel{}}
	var endpoint, key, runtimeVoice string
	if doc.Runtime != nil {
		view.RuntimeState = clip(strings.TrimSpace(doc.Runtime.State), 32)
		endpoint = strings.TrimSpace(doc.Runtime.BaseURL)
		key = strings.TrimSpace(doc.Runtime.KeyFile)
		if doc.Runtime.ActiveModel != nil && ValidModelID(*doc.Runtime.ActiveModel) {
			view.ActiveModel = *doc.Runtime.ActiveModel
		}
		if doc.Runtime.DefaultVoice != nil && validVoiceID(*doc.Runtime.DefaultVoice) {
			runtimeVoice = *doc.Runtime.DefaultVoice
		}
	}
	if view.ActiveModel == "" && doc.Config != nil && doc.Config.ModelID != nil && ValidModelID(*doc.Config.ModelID) {
		view.ActiveModel = *doc.Config.ModelID
	}
	seen := map[string]bool{}
	for _, item := range doc.Models {
		if len(view.Models) >= 64 {
			break
		}
		var row voiceModelDoc
		if json.Unmarshal(item, &row) != nil || !ValidModelID(row.ID) || seen[row.ID] || !voiceStates[row.State] {
			continue
		}
		engine := safeEngine(row.Engine)
		if engine == "" {
			continue
		}
		seen[row.ID] = true
		model := VoiceModel{
			ID: row.ID, Name: clip(strings.TrimSpace(row.Name), 200), Engine: engine,
			Languages: clipLanguages(row.Languages), DiskBytes: row.DiskBytes, RAMBytes: row.RAMBytes,
			VRAMBytes: row.VRAMBytes, GPUSupported: row.GPUSupported, State: row.State, Active: row.Active,
		}
		if model.Name == "" {
			model.Name = model.ID
		}
		if voiceQuality[row.QualityRating] {
			model.Quality = row.QualityRating
		}
		if row.DefaultVoice != nil && validVoiceID(*row.DefaultVoice) {
			model.DefaultVoice = *row.DefaultVoice
		}
		for _, rawVoice := range row.Voices {
			if len(model.Voices) >= 64 {
				break
			}
			opt, ok := parseVoiceOption(rawVoice)
			if !ok {
				continue
			}
			model.Voices = append(model.Voices, opt)
		}
		if model.DefaultVoice == "" && runtimeVoice != "" && (model.ID == view.ActiveModel || model.Active || model.State == "loaded") {
			model.DefaultVoice = runtimeVoice
		}
		if row.Download != nil && row.State == "downloading" {
			model.DoneBytes = int64(row.Download.DoneBytes)
			model.TotalBytes = int64(row.Download.TotalBytes)
			model.BytesPerSecond = int64(row.Download.BytesPerSecond)
			model.Phase = row.Download.Step
			model.Source = clip(strings.TrimSpace(row.Download.Source), 200)
			if model.TotalBytes > 0 && model.DoneBytes >= 0 && model.DoneBytes <= model.TotalBytes {
				model.Progress = float64(model.DoneBytes) / float64(model.TotalBytes)
			}
		}
		if row.Error != nil {
			model.ErrorCode = clip(strings.TrimSpace(row.Error.Code), 128)
			model.ErrorDetail = clip(strings.TrimSpace(row.Error.Message), 400)
		}
		view.Models = append(view.Models, model)
	}
	return view, endpoint, key, nil
}

func clipLanguages(langs []string) []string {
	if len(langs) == 0 {
		return nil
	}
	out := make([]string, 0, min(len(langs), 32))
	for _, lang := range langs {
		lang = clip(strings.TrimSpace(lang), 32)
		if lang == "" {
			continue
		}
		out = append(out, lang)
		if len(out) == 32 {
			break
		}
	}
	return out
}

func safeEngine(s string) string {
	s = strings.TrimSpace(s)
	if s == "" || len(s) > 64 {
		return ""
	}
	for _, r := range s {
		if r <= ' ' || r > 127 {
			return ""
		}
	}
	return s
}

func validVoiceID(id string) bool {
	return voiceIDPattern.MatchString(id)
}

func unsupportedCode(kind string) string {
	if kind == "tts" {
		return codeTtsUnsupported
	}
	return codeSpeechUnsupported
}

func voiceUnsupported(output string, err error) bool {
	text := strings.ToLower(output + errText(err, ""))
	return strings.Contains(text, "invalid choice") || strings.Contains(text, "unrecognized arguments") || strings.Contains(text, "no such command")
}

func errText(err error, output string) string {
	if err != nil && strings.TrimSpace(err.Error()) != "" {
		return strings.TrimSpace(err.Error())
	}
	return strings.TrimSpace(output)
}

func boolPtr(v bool) *bool { return &v }

func withPythonPreload(env []string, dir string) []string {
	dir = strings.TrimSpace(dir)
	if dir == "" {
		return env
	}
	sep := string(os.PathListSeparator)
	for i, entry := range env {
		key, val, ok := strings.Cut(entry, "=")
		if !ok || !strings.EqualFold(key, "PYTHONPATH") {
			continue
		}
		if pathListHas(val, dir) {
			return env
		}
		if val == "" {
			env[i] = key + "=" + dir
		} else {
			env[i] = key + "=" + dir + sep + val
		}
		return env
	}
	return append(env, "PYTHONPATH="+dir)
}

func pathListHas(list, target string) bool {
	cleaned := strings.ToLower(filepath.Clean(target))
	for _, entry := range filepath.SplitList(list) {
		if strings.ToLower(filepath.Clean(entry)) == cleaned {
			return true
		}
	}
	return false
}

func parseVoiceOption(raw json.RawMessage) (VoiceOption, bool) {
	var id string
	if json.Unmarshal(raw, &id) == nil && validVoiceID(id) {
		return VoiceOption{ID: id, Name: id}, true
	}
	var voice struct {
		ID       string  `json:"id"`
		Name     string  `json:"name"`
		Language *string `json:"language"`
	}
	if json.Unmarshal(raw, &voice) != nil || !validVoiceID(voice.ID) {
		return VoiceOption{}, false
	}
	opt := VoiceOption{ID: voice.ID, Name: clip(strings.TrimSpace(voice.Name), 128)}
	if opt.Name == "" {
		opt.Name = opt.ID
	}
	if voice.Language != nil {
		opt.Language = clip(strings.TrimSpace(*voice.Language), 32)
	}
	return opt, true
}

func (n *lane) pickVoice(id string) string {
	var choices map[string]string
	if n.lib != nil {
		choices = n.lib.voiceChoices()
	}
	n.mu.Lock()
	defer n.mu.Unlock()
	for _, model := range n.view.Models {
		if model.ID != id {
			continue
		}
		if voiceFits(model, choices[id]) {
			return choices[id]
		}
		if validVoiceID(model.DefaultVoice) {
			return model.DefaultVoice
		}
		if len(model.Voices) > 0 && validVoiceID(model.Voices[0].ID) {
			return model.Voices[0].ID
		}
	}
	return ""
}

// UseVoice 记住这颗朗读模型要用的音色。会话、偶像和其他朗读都读这份选择，重启以后还在。
// 音色不在这颗模型的目录里时不记。模型还没出现在目录里时也不记。
func (l *Library) UseVoice(modelID, voice string) (VoiceView, error) {
	if l == nil || l.tts == nil {
		return VoiceView{}, fmt.Errorf("%s", CodeModelUnknown)
	}
	if !ValidModelID(modelID) || !validVoiceID(voice) {
		return VoiceView{}, fmt.Errorf("%s", codeVoiceUnknown)
	}
	view := l.tts.snapshot()
	found := false
	for _, model := range view.Models {
		if model.ID != modelID {
			continue
		}
		found = true
		if len(model.Voices) > 0 && !voiceFits(model, voice) {
			return VoiceView{}, fmt.Errorf("%s", codeVoiceUnknown)
		}
	}
	if !found {
		return VoiceView{}, fmt.Errorf("%s", codeVoiceUnknown)
	}
	if err := l.saveVoice(modelID, voice); err != nil {
		return VoiceView{}, err
	}
	return l.tts.snapshot(), nil
}

func voiceFits(model VoiceModel, voice string) bool {
	if !validVoiceID(voice) {
		return false
	}
	if len(model.Voices) == 0 {
		return true
	}
	for _, opt := range model.Voices {
		if opt.ID == voice {
			return true
		}
	}
	return false
}

func (l *Library) voiceFile() string {
	return filepath.Join(l.root, "state", "tts-voices.json")
}

func (l *Library) voiceChoices() map[string]string {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureChoicesLocked()
	out := make(map[string]string, len(l.choices))
	for id, voice := range l.choices {
		out[id] = voice
	}
	return out
}

func (l *Library) saveVoice(modelID, voice string) error {
	l.mu.Lock()
	defer l.mu.Unlock()
	l.ensureChoicesLocked()
	if l.choices == nil {
		l.choices = map[string]string{}
	}
	l.choices[modelID] = voice
	return l.writeChoicesLocked()
}

func (l *Library) ensureChoicesLocked() {
	if l.choicesLoaded {
		return
	}
	l.choicesLoaded = true
	l.choices = map[string]string{}
	raw, err := os.ReadFile(l.voiceFile())
	if err != nil {
		return
	}
	var doc map[string]string
	if json.Unmarshal(raw, &doc) != nil {
		return
	}
	for id, voice := range doc {
		if ValidModelID(id) && validVoiceID(voice) {
			l.choices[id] = voice
		}
	}
}

func (l *Library) writeChoicesLocked() error {
	if strings.TrimSpace(l.root) == "" {
		return fmt.Errorf("%s", CodeToolFailed)
	}
	if err := os.MkdirAll(filepath.Dir(l.voiceFile()), 0o755); err != nil {
		return err
	}
	raw, err := json.MarshalIndent(l.choices, "", "  ")
	if err != nil {
		return err
	}
	raw = append(raw, '\n')
	return os.WriteFile(l.voiceFile(), raw, 0o644)
}

// attachVoices 在 status 没带音色时，用 localmodels tts voices 补上。Linger 也是这样拿目录的。
func (n *lane) attachVoices(ctx context.Context, view *VoiceView) {
	if n == nil || view == nil {
		return
	}
	for i := range view.Models {
		model := &view.Models[i]
		if len(model.Voices) > 0 {
			n.storeVoices(model.ID, model.Voices)
			continue
		}
		if cached, ok := n.cachedVoices(model.ID); ok {
			model.Voices = cached
			if model.DefaultVoice == "" && len(cached) > 0 {
				model.DefaultVoice = cached[0].ID
			}
			continue
		}
		if model.State != "idle" && model.State != "loaded" {
			continue
		}
		voices, err := n.fetchVoices(ctx, model.ID)
		if err != nil {
			continue
		}
		n.storeVoices(model.ID, voices)
		model.Voices = voices
		if model.DefaultVoice == "" && len(voices) > 0 {
			model.DefaultVoice = voices[0].ID
		}
	}
}

func (n *lane) cachedVoices(id string) ([]VoiceOption, bool) {
	n.mu.Lock()
	defer n.mu.Unlock()
	voices, ok := n.voices[id]
	if !ok {
		return nil, false
	}
	return append([]VoiceOption(nil), voices...), true
}

func (n *lane) storeVoices(id string, voices []VoiceOption) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.voices == nil {
		n.voices = map[string][]VoiceOption{}
	}
	n.voices[id] = append([]VoiceOption(nil), voices...)
}

func (n *lane) fetchVoices(ctx context.Context, id string) ([]VoiceOption, error) {
	if !ValidModelID(id) || n.lib == nil {
		return nil, fmt.Errorf("%s", CodeModelUnknown)
	}
	out, code, err := n.lib.runVoice(ctx, n.kind, n.command(voiceAction{Name: "voices", Model: id}), nil)
	if err != nil || code != 0 {
		return nil, fmt.Errorf("%s", CodeToolFailed)
	}
	return parseTtsVoices([]byte(out))
}

func parseTtsVoices(raw []byte) ([]VoiceOption, error) {
	raw = lastJSONObject(raw)
	var doc struct {
		Schema string            `json:"schema"`
		OK     *bool             `json:"ok"`
		Voices []json.RawMessage `json:"voices"`
	}
	if json.Unmarshal(raw, &doc) != nil || doc.Schema != ttsVoicesSchema {
		return nil, fmt.Errorf("%s", CodeToolFailed)
	}
	if doc.OK != nil && !*doc.OK {
		return nil, fmt.Errorf("%s", CodeToolFailed)
	}
	out := make([]VoiceOption, 0, len(doc.Voices))
	for _, rawVoice := range doc.Voices {
		if len(out) >= 64 {
			break
		}
		opt, ok := parseVoiceOption(rawVoice)
		if ok {
			out = append(out, opt)
		}
	}
	return out, nil
}

func speechPayload(contentType string, raw []byte) ([]byte, string, error) {
	if contentType == "" {
		contentType = "audio/wav"
	}
	if len(raw) == 0 || raw[0] != '{' {
		return raw, contentType, nil
	}
	var doc struct {
		Audio       string `json:"audio"`
		AudioBase64 string `json:"audio_base64"`
		Data        string `json:"data"`
	}
	if json.Unmarshal(raw, &doc) != nil {
		return raw, contentType, nil
	}
	encoded := strings.TrimSpace(doc.Audio)
	if encoded == "" {
		encoded = strings.TrimSpace(doc.AudioBase64)
	}
	if encoded == "" {
		encoded = strings.TrimSpace(doc.Data)
	}
	if encoded == "" {
		return raw, contentType, nil
	}
	decoded, err := base64.StdEncoding.DecodeString(encoded)
	if err != nil || len(decoded) == 0 {
		return nil, "", fmt.Errorf("%s", CodeToolFailed)
	}
	if strings.Contains(contentType, "json") || contentType == "" {
		contentType = "audio/wav"
	}
	return decoded, contentType, nil
}

func speechWeight(text string) float64 {
	var total float64
	for _, r := range text {
		if r > 0x7f {
			total += 3.5
		} else {
			total++
		}
	}
	return total
}

func splitSpeak(text string) []string {
	text = strings.TrimSpace(text)
	if text == "" {
		return nil
	}
	if speechWeight(text) <= speakPackWeight {
		return []string{withPause(text)}
	}
	var parts []string
	var b strings.Builder
	flush := func() {
		s := strings.TrimSpace(b.String())
		b.Reset()
		if s == "" {
			return
		}
		if speechWeight(s) <= speakPackWeight {
			parts = append(parts, s)
			return
		}
		parts = append(parts, splitSpeakHard(s)...)
	}
	for _, r := range text {
		b.WriteRune(r)
		if r == '.' || r == '!' || r == '?' || r == '。' || r == '！' || r == '？' || r == '\n' ||
			r == '，' || r == ',' || r == '、' || r == '；' || r == ';' || r == '：' || r == ':' {
			flush()
		}
	}
	flush()
	packed := packSpeak(parts)
	for i, part := range packed {
		packed[i] = withPause(part)
	}
	return packed
}

// withPause 给还没停顿的一块补上句号。逗号收不住最后一个字，句末的逗号改成句号。
// 已经顶到长度上限时不再加，避免一块超重。
func withPause(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if swapped, ok := swapPauseTail(s); ok {
		return swapped
	}
	if speakEndsPause(s) {
		return s
	}
	mark := "."
	r, _ := utf8.DecodeLastRuneInString(s)
	if r > 0x7f {
		mark = "。"
	}
	if speechWeight(s)+speechWeight(mark) > speakChunkWeight+4 {
		return s
	}
	return s + mark
}

func swapPauseTail(s string) (string, bool) {
	r, size := utf8.DecodeLastRuneInString(s)
	var mark string
	switch r {
	case '，', '、', '；', '：':
		mark = "。"
	case ',', ';', ':':
		mark = "."
	default:
		return s, false
	}
	base := strings.TrimSpace(s[:len(s)-size])
	if base == "" {
		return "", true
	}
	return base + mark, true
}

func speakEndsPause(s string) bool {
	r, _ := utf8.DecodeLastRuneInString(s)
	switch r {
	case '.', '!', '?', '。', '！', '？':
		return true
	default:
		return false
	}
}

func splitSpeakHard(text string) []string {
	var out []string
	var b strings.Builder
	var weight float64
	for _, r := range text {
		add := 1.0
		if r > 0x7f {
			add = 3.5
		}
		if b.Len() > 0 && weight+add > speakPackWeight {
			out = append(out, b.String())
			b.Reset()
			weight = 0
		}
		b.WriteRune(r)
		weight += add
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}

func packSpeak(parts []string) []string {
	var out []string
	var b strings.Builder
	var weight float64
	flush := func() {
		if b.Len() == 0 {
			return
		}
		out = append(out, strings.TrimSpace(b.String()))
		b.Reset()
		weight = 0
	}
	for _, part := range parts {
		partWeight := speechWeight(part)
		if b.Len() > 0 && weight+partWeight > speakPackWeight {
			flush()
		}
		if b.Len() > 0 {
			last, _ := utf8.DecodeLastRuneInString(b.String())
			if last <= 0x7f {
				b.WriteByte(' ')
				weight++
			}
		}
		b.WriteString(part)
		weight += partWeight
	}
	flush()
	return out
}

// withSpeakGaps 在两段合成结果之间补一小段静音，避免后一句的开头贴上前一句被切掉的字尾。
func withSpeakGaps(clips [][]byte) [][]byte {
	if len(clips) < 2 {
		return clips
	}
	format, channels, rate, bits, _, ok := readWav(clips[0])
	if !ok {
		return clips
	}
	gap := silenceWav(format, channels, rate, bits, 160)
	if len(gap) == 0 {
		return clips
	}
	out := make([][]byte, 0, len(clips)*2-1)
	for i, clip := range clips {
		if i > 0 {
			out = append(out, gap)
		}
		out = append(out, clip)
	}
	return out
}

func silenceWav(format, channels uint16, rate uint32, bits uint16, ms int) []byte {
	block := int(channels) * int(bits) / 8
	if block <= 0 || rate == 0 || ms <= 0 {
		return nil
	}
	n := int(rate) * block * ms / 1000
	n -= n % block
	if n <= 0 {
		return nil
	}
	return writeWav(format, channels, rate, bits, make([]byte, n))
}

func joinWav(clips [][]byte) ([]byte, bool) {
	if len(clips) == 0 {
		return nil, false
	}
	var format, channels, bits uint16
	var rate uint32
	var data []byte
	for i, clip := range clips {
		gotFormat, gotChannels, gotRate, gotBits, gotData, ok := readWav(clip)
		if !ok {
			return nil, false
		}
		if i == 0 {
			format, channels, rate, bits = gotFormat, gotChannels, gotRate, gotBits
		} else if gotFormat != format || gotChannels != channels || gotRate != rate || gotBits != bits {
			return nil, false
		}
		data = append(data, gotData...)
	}
	return writeWav(format, channels, rate, bits, data), true
}

func readWav(raw []byte) (format, channels uint16, rate uint32, bits uint16, data []byte, ok bool) {
	if len(raw) < 12 || string(raw[0:4]) != "RIFF" || string(raw[8:12]) != "WAVE" {
		return 0, 0, 0, 0, nil, false
	}
	off := 12
	var fmtBody []byte
	for off+8 <= len(raw) {
		id := string(raw[off : off+4])
		size := int(binary.LittleEndian.Uint32(raw[off+4 : off+8]))
		off += 8
		if size < 0 || off+size > len(raw) {
			return 0, 0, 0, 0, nil, false
		}
		chunk := raw[off : off+size]
		off += size
		if size%2 == 1 && off < len(raw) {
			off++
		}
		switch id {
		case "fmt ":
			fmtBody = chunk
		case "data":
			data = append([]byte(nil), chunk...)
		}
	}
	if len(fmtBody) < 16 || data == nil {
		return 0, 0, 0, 0, nil, false
	}
	format = binary.LittleEndian.Uint16(fmtBody[0:2])
	channels = binary.LittleEndian.Uint16(fmtBody[2:4])
	rate = binary.LittleEndian.Uint32(fmtBody[4:8])
	bits = binary.LittleEndian.Uint16(fmtBody[14:16])
	if format == 0 || channels == 0 || rate == 0 || bits == 0 {
		return 0, 0, 0, 0, nil, false
	}
	return format, channels, rate, bits, data, true
}

func writeWav(format, channels uint16, rate uint32, bits uint16, data []byte) []byte {
	block := uint16(int(channels) * int(bits) / 8)
	if block == 0 {
		block = 2
	}
	byteRate := rate * uint32(block)
	buf := make([]byte, 44+len(data))
	copy(buf[0:4], "RIFF")
	binary.LittleEndian.PutUint32(buf[4:8], uint32(36+len(data)))
	copy(buf[8:12], "WAVE")
	copy(buf[12:16], "fmt ")
	binary.LittleEndian.PutUint32(buf[16:20], 16)
	binary.LittleEndian.PutUint16(buf[20:22], format)
	binary.LittleEndian.PutUint16(buf[22:24], channels)
	binary.LittleEndian.PutUint32(buf[24:28], rate)
	binary.LittleEndian.PutUint32(buf[28:32], byteRate)
	binary.LittleEndian.PutUint16(buf[32:34], block)
	binary.LittleEndian.PutUint16(buf[34:36], bits)
	copy(buf[36:40], "data")
	binary.LittleEndian.PutUint32(buf[40:44], uint32(len(data)))
	copy(buf[44:], data)
	return buf
}
