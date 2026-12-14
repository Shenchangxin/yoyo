package app

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"strings"

	"github.com/Shenchangxin/yoyo/internal/localmodels"
)

// LocalVoice 处理设置页上的本地听写和朗读。kind 只能是 speech 或 tts。
// 听写和朗读都要用户自己点启动。这里不会在打开页面时把模型拉起来。
func (a *App) LocalVoice(ctx context.Context, op string, raw json.RawMessage) (any, error) {
	var p struct {
		Kind     string `json:"kind"`
		ID       string `json:"id"`
		Refresh  bool   `json:"refresh"`
		Language string `json:"language"`
		Audio    string `json:"audio"`
		Voice    string `json:"voice"`
		Text     string `json:"text"`
	}
	_ = json.Unmarshal(raw, &p)
	kind := strings.TrimSpace(p.Kind)
	if a == nil || a.local == nil {
		if op == "status" {
			return localmodels.VoiceView{Kind: kind, Models: []localmodels.VoiceModel{}}, nil
		}
		return nil, fmt.Errorf("local models are not running")
	}
	switch op {
	case "status":
		return a.local.VoiceStatus(ctx, kind, p.Refresh)
	case "download":
		return a.local.VoiceDownload(ctx, kind, p.ID)
	case "load":
		return a.local.VoiceLoad(ctx, kind, p.ID)
	case "unload":
		return a.local.VoiceUnload(ctx, kind, p.ID)
	case "remove":
		return a.local.VoiceRemove(ctx, kind, p.ID)
	case "cancel":
		return a.local.VoiceCancel(kind, p.ID)
	case "transcribe":
		return a.local.Transcribe(ctx, p.ID, p.Language, p.Audio)
	case "speak":
		return a.local.Speak(ctx, p.ID, p.Voice, p.Text)
	case "voice":
		if kind != "tts" {
			return nil, fmt.Errorf("%s", localmodels.CodeModelUnknown)
		}
		return a.local.UseVoice(p.ID, p.Voice)
	default:
		return nil, fmt.Errorf("%s", localmodels.CodeModelUnknown)
	}
}

// localTTS 在有一颗已经启动的朗读模型时，用它把文字读出来。
// used 为假表示没有启动的朗读模型，调用方继续走原来的语音服务。
// 启动了但没读出来时 used 为真，并带上错误，不再改去云端。
func (a *App) localTTS(ctx context.Context, text, instructions string) ([]byte, string, bool, error) {
	if a == nil || a.local == nil {
		return nil, "", false, nil
	}
	view, err := a.local.VoiceStatus(ctx, "tts", false)
	if err != nil {
		return nil, "", false, nil
	}
	var model localmodels.VoiceModel
	found := false
	for _, item := range view.Models {
		if item.State == "loaded" && item.ID != "" {
			model = item
			found = true
			break
		}
	}
	if !found {
		return nil, "", false, nil
	}
	// DefaultVoice 已经叠过用户选定的音色。没选过时才是模型自带的那条。
	voice := strings.TrimSpace(model.DefaultVoice)
	if voice == "" && len(model.Voices) > 0 {
		voice = strings.TrimSpace(model.Voices[0].ID)
	}
	text = clipRunes(strings.TrimSpace(text), 2000)
	spoken, err := a.local.SpeakWith(ctx, model.ID, voice, text, instructions)
	if err != nil {
		return nil, "", true, err
	}
	raw, err := base64.StdEncoding.DecodeString(spoken.AudioBase64)
	if err != nil || len(raw) == 0 {
		return nil, "", true, fmt.Errorf("%s", localmodels.CodeToolFailed)
	}
	ctype := spoken.ContentType
	if ctype == "" {
		ctype = "audio/wav"
	}
	return raw, ctype, true, nil
}
