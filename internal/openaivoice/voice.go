// Package openaivoice 在官方 OpenAI 上朗读文本。
// /v1/audio/speech 上的 tts-1、tts-1-hd 和 gpt-4o-mini-tts 将在 2027-01-06 关闭，替代模型 gpt-realtime-2.1-mini 只接受 Realtime API。
// 兼容网关和本地服务仍走原来的 HTTP 语音接口，不经过这里。
package openaivoice

import (
	"context"
	"encoding/base64"
	"encoding/binary"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strings"
	"time"

	"github.com/coder/websocket"
)

// DefaultModel 是官方 OpenAI 朗读使用的 Realtime 模型。
const DefaultModel = "gpt-realtime-2.1-mini"

const (
	pcmRate     = 24000
	maxAudio    = 8 << 20
	readLimit   = 16 << 20
	speakTimout = 2 * time.Minute
)

// Request 是一次官方 OpenAI 朗读。Endpoint 用来拼 Realtime 地址，空则用 api.openai.com。
type Request struct {
	Endpoint     string
	Key          string
	Model        string
	Voice        string
	Text         string
	Instructions string
	Speed        float64
}

// Official 判断地址是不是 api.openai.com。空地址按官方处理，因为调用方会回落到这个主机。
func Official(endpoint string) bool {
	endpoint = strings.TrimSpace(endpoint)
	if endpoint == "" {
		return true
	}
	if !strings.Contains(endpoint, "://") {
		endpoint = "https://" + endpoint
	}
	u, err := url.Parse(endpoint)
	if err != nil {
		return false
	}
	return strings.EqualFold(u.Hostname(), "api.openai.com")
}

// UseRealtime 在官方 OpenAI 地址上返回真。这些地址上的旧语音模型不能再靠改名字继续走 /audio/speech。
func UseRealtime(endpoint, model string) bool {
	_ = model
	return Official(endpoint)
}

// SpeechModel 把空名字和已宣布关闭的语音模型收成 DefaultModel。已经是 Realtime 模型的名字保持原样。
func SpeechModel(model string) string {
	m := strings.TrimSpace(model)
	if m == "" || retiredSpeech(m) || !strings.Contains(strings.ToLower(m), "realtime") {
		return DefaultModel
	}
	return m
}

// Voice 把 Realtime 不提供的旧音色换成还在的相近音色。空名字用 alloy。
func Voice(voice string) string {
	switch strings.ToLower(strings.TrimSpace(voice)) {
	case "", "alloy":
		return "alloy"
	case "ash", "ballad", "coral", "echo", "sage", "shimmer", "verse", "marin", "cedar":
		return strings.ToLower(strings.TrimSpace(voice))
	case "nova":
		return "coral"
	case "onyx":
		return "ash"
	case "fable":
		return "verse"
	default:
		return "alloy"
	}
}

// Speak 打开一条 Realtime 会话，让模型按原文朗读，并把 24 kHz PCM 收成 WAV。
func Speak(ctx context.Context, req Request) ([]byte, string, error) {
	text := strings.TrimSpace(req.Text)
	if text == "" {
		return nil, "", fmt.Errorf("empty speech")
	}
	if strings.TrimSpace(req.Key) == "" {
		return nil, "", fmt.Errorf("openai speech key missing")
	}
	if ctx == nil {
		ctx = context.Background()
	}
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, speakTimout)
		defer cancel()
	}

	model := SpeechModel(req.Model)
	conn, _, err := websocket.Dial(ctx, realtimeURL(req.Endpoint, model), &websocket.DialOptions{
		HTTPHeader: http.Header{"Authorization": []string{"Bearer " + strings.TrimSpace(req.Key)}},
	})
	if err != nil {
		return nil, "", fmt.Errorf("openai realtime: %w", err)
	}
	defer conn.CloseNow()
	conn.SetReadLimit(readLimit)

	if err := waitSessionCreated(ctx, conn); err != nil {
		return nil, "", err
	}
	if err := writeJSON(ctx, conn, sessionUpdate(req, model)); err != nil {
		return nil, "", err
	}
	if err := writeJSON(ctx, conn, map[string]any{
		"type": "conversation.item.create",
		"item": map[string]any{
			"type": "message",
			"role": "user",
			"content": []map[string]string{
				{"type": "input_text", "text": text},
			},
		},
	}); err != nil {
		return nil, "", err
	}
	if err := writeJSON(ctx, conn, map[string]any{
		"type":     "response.create",
		"response": map[string]any{"output_modalities": []string{"audio"}},
	}); err != nil {
		return nil, "", err
	}

	pcm, err := collectPCM(ctx, conn)
	if err != nil {
		return nil, "", err
	}
	_ = conn.Close(websocket.StatusNormalClosure, "")
	return pcmWAV(pcm, pcmRate), "audio/wav", nil
}

func retiredSpeech(model string) bool {
	m := strings.ToLower(strings.TrimSpace(model))
	switch m {
	case "tts-1", "tts-1-hd", "gpt-4o-mini-tts", "gpt-4o-mini-tts-2025-03-20", "gpt-4o-mini-tts-2025-12-15":
		return true
	}
	return strings.HasPrefix(m, "gpt-4o-mini-tts-")
}

func realtimeURL(endpoint, model string) string {
	host := "api.openai.com"
	scheme := "wss"
	endpoint = strings.TrimSpace(endpoint)
	if endpoint != "" {
		raw := endpoint
		if !strings.Contains(raw, "://") {
			raw = "https://" + raw
		}
		if u, err := url.Parse(raw); err == nil && u.Host != "" {
			host = u.Host
			if u.Scheme == "http" || u.Scheme == "ws" {
				scheme = "ws"
			}
		}
	}
	q := url.Values{"model": {model}}
	return scheme + "://" + host + "/v1/realtime?" + q.Encode()
}

func sessionUpdate(req Request, model string) map[string]any {
	output := map[string]any{
		"voice":  Voice(req.Voice),
		"format": map[string]any{"type": "audio/pcm", "rate": pcmRate},
	}
	if speed := clampSpeed(req.Speed); speed > 0 {
		output["speed"] = speed
	}
	return map[string]any{
		"type": "session.update",
		"session": map[string]any{
			"type":              "realtime",
			"model":             model,
			"instructions":      speakInstructions(req.Instructions),
			"output_modalities": []string{"audio"},
			"audio": map[string]any{
				"input":  map[string]any{"turn_detection": nil},
				"output": output,
			},
		},
	}
}

func speakInstructions(extra string) string {
	base := "Read the user's text aloud exactly as written. Do not answer questions, and do not add greetings, commentary, or extra words."
	extra = strings.TrimSpace(extra)
	if extra == "" {
		return base
	}
	return base + " " + extra
}

func clampSpeed(speed float64) float64 {
	if speed <= 0 || (speed >= 0.99 && speed <= 1.01) {
		return 0
	}
	if speed < 0.25 {
		return 0.25
	}
	if speed > 1.5 {
		return 1.5
	}
	return speed
}

func waitSessionCreated(ctx context.Context, conn *websocket.Conn) error {
	for {
		ev, err := readEvent(ctx, conn)
		if err != nil {
			return err
		}
		switch ev.Type {
		case "session.created":
			return nil
		case "error":
			return ev.error()
		}
	}
}

func collectPCM(ctx context.Context, conn *websocket.Conn) ([]byte, error) {
	var pcm []byte
	for {
		ev, err := readEvent(ctx, conn)
		if err != nil {
			return nil, err
		}
		switch ev.Type {
		case "error":
			return nil, ev.error()
		case "response.output_audio.delta", "response.audio.delta":
			chunk, err := base64.StdEncoding.DecodeString(ev.Delta)
			if err != nil {
				return nil, fmt.Errorf("openai realtime audio: %w", err)
			}
			if len(pcm)+len(chunk) > maxAudio {
				return nil, fmt.Errorf("openai realtime audio exceeds %d bytes", maxAudio)
			}
			pcm = append(pcm, chunk...)
		case "response.done":
			if ev.Response.Status != "" && ev.Response.Status != "completed" {
				return nil, fmt.Errorf("openai realtime status %s", ev.Response.Status)
			}
			if len(pcm) < 32 {
				return nil, fmt.Errorf("openai realtime returned empty audio")
			}
			return pcm, nil
		}
	}
}

type realtimeEvent struct {
	Type  string `json:"type"`
	Delta string `json:"delta"`
	Error *struct {
		Message string `json:"message"`
	} `json:"error"`
	Response struct {
		Status string `json:"status"`
	} `json:"response"`
}

func (ev realtimeEvent) error() error {
	if ev.Error != nil && strings.TrimSpace(ev.Error.Message) != "" {
		return fmt.Errorf("openai realtime: %s", ev.Error.Message)
	}
	return fmt.Errorf("openai realtime error")
}

func readEvent(ctx context.Context, conn *websocket.Conn) (realtimeEvent, error) {
	_, msg, err := conn.Read(ctx)
	if err != nil {
		return realtimeEvent{}, fmt.Errorf("openai realtime: %w", err)
	}
	var ev realtimeEvent
	if err := json.Unmarshal(msg, &ev); err != nil {
		return realtimeEvent{}, fmt.Errorf("openai realtime: bad event")
	}
	return ev, nil
}

func writeJSON(ctx context.Context, conn *websocket.Conn, v any) error {
	raw, err := json.Marshal(v)
	if err != nil {
		return err
	}
	if err := conn.Write(ctx, websocket.MessageText, raw); err != nil {
		return fmt.Errorf("openai realtime: %w", err)
	}
	return nil
}

func pcmWAV(pcm []byte, rate int) []byte {
	const (
		channels      = 1
		bitsPerSample = 16
	)
	byteRate := rate * channels * bitsPerSample / 8
	blockAlign := channels * bitsPerSample / 8
	out := make([]byte, 44+len(pcm))
	copy(out[0:], "RIFF")
	binary.LittleEndian.PutUint32(out[4:], uint32(36+len(pcm)))
	copy(out[8:], "WAVE")
	copy(out[12:], "fmt ")
	binary.LittleEndian.PutUint32(out[16:], 16)
	binary.LittleEndian.PutUint16(out[20:], 1)
	binary.LittleEndian.PutUint16(out[22:], channels)
	binary.LittleEndian.PutUint32(out[24:], uint32(rate))
	binary.LittleEndian.PutUint32(out[28:], uint32(byteRate))
	binary.LittleEndian.PutUint16(out[32:], uint16(blockAlign))
	binary.LittleEndian.PutUint16(out[34:], bitsPerSample)
	copy(out[36:], "data")
	binary.LittleEndian.PutUint32(out[40:], uint32(len(pcm)))
	copy(out[44:], pcm)
	return out
}
