// 短片的角色、风格、预设和模板目录，以及按编号查找。
// 不保存工程，也不生成画面。

package video

import (
	"fmt"
	"strings"
)

// StudioCharacter 是短片目录里的一种出镜角色。
type StudioCharacter struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Hint string `json:"hint"`
	// Preserve 是写进镜头提示、要求保住的外形。
	Preserve string `json:"preserve"`
	// Prohibit 是写进镜头提示、要求不要出现的东西。
	Prohibit string   `json:"prohibit"`
	Tags     []string `json:"tags,omitempty"`
}

// StudioStyle 是短片目录里的一种画面风格。
type StudioStyle struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Hint string `json:"hint"`
	// Contract 是这一风格必须满足的画面约定。
	Contract string `json:"contract"`
	// Forbid 是这一风格明确不要的东西。
	Forbid string `json:"forbid"`
}

// StudioPreset 是一条输出预设，带画幅、平台和目标秒数。
type StudioPreset struct {
	ID       string `json:"id"`
	Name     string `json:"name"`
	Hint     string `json:"hint"`
	Aspect   string `json:"aspect"`
	Platform string `json:"platform"`
	Duration int    `json:"duration"`
}

// StudioTemplate 是一套开拍模板，指向预设、风格和角色。
type StudioTemplate struct {
	ID          string   `json:"id"`
	Title       string   `json:"title"`
	Hint        string   `json:"hint"`
	PresetID    string   `json:"preset_id"`
	Style       string   `json:"style"`
	CharacterID string   `json:"character_id"`
	Platform    string   `json:"platform"`
	Tone        string   `json:"tone"`
	Tags        []string `json:"tags,omitempty"`
}

// StudioCharacters 返回内置的出镜角色。
func StudioCharacters() []StudioCharacter {
	return []StudioCharacter{
		{ID: "presenter", Name: "口播主持", Hint: "干净出镜、对镜头说话", Preserve: "one adult presenter facing camera, clear face, simple clothing, even lighting", Prohibit: "crowd, extra faces, heavy makeup, costume, text overlay", Tags: []string{"ugc", "talk"}},
		{ID: "student", Name: "学生", Hint: "校园/学习向", Preserve: "young student, school-casual clothes, simple background", Prohibit: "uniform fetish, extra people, brand logos", Tags: []string{"edu"}},
		{ID: "maker", Name: "创作者", Hint: "桌面/手作特写", Preserve: "hands and desk, tools in frame, practical lighting", Prohibit: "unrelated faces, cluttered ads", Tags: []string{"howto"}},
		{ID: "reviewer", Name: "测评", Hint: "产品特写+人", Preserve: "one reviewer with a single product hero, clean table", Prohibit: "fake luxury set, extra products", Tags: []string{"product"}},
		{ID: "narrator", Name: "画外音", Hint: "不出镜，只出画面", Preserve: "no presenter face, scenes and objects carry the story", Prohibit: "talking head, lip sync", Tags: []string{"explainer"}},
		{ID: "cast", Name: "双人对话", Hint: "两个人物保持外形", Preserve: "exactly two characters, consistent hair and clothes across shots", Prohibit: "extra people, costume changes", Tags: []string{"story"}},
	}
}

// StudioStyles 返回内置的短片画面风格。
func StudioStyles() []StudioStyle {
	return []StudioStyle{
		{ID: "clean-ugc", Name: "干净 UGC", Hint: "手机纪实", Contract: "natural phone video still, daylight, slight grain, 9:16 framing", Forbid: "cinematic anamorphic, heavy CGI, watermarks"},
		{ID: "paper", Name: "纸上讲解", Hint: "静帧+运镜讲解", Contract: "flat illustration, limited palette, clear silhouettes, readable at 9:16", Forbid: "photoreal faces, busy textures"},
		{ID: "cinematic", Name: "电影感", Hint: "浅景深短片", Contract: "cinematic still, shallow depth, motivated light, 16:9 or 9:16", Forbid: "stock-photo smiles, neon UI"},
		{ID: "anime", Name: "动漫", Hint: "稳定角色线", Contract: "consistent anime character, clean line, limited shading", Forbid: "photoreal skin, extra fingers"},
		{ID: "3d", Name: "三维", Hint: "体积光产品/角色", Contract: "stylized 3d render, soft studio light, consistent materials", Forbid: "live-action plates"},
	}
}

// StudioPresets 返回内置的画幅和平台预设。
func StudioPresets() []StudioPreset {
	return []StudioPreset{
		{ID: "douyin-shorts", Name: "抖音竖屏", Hint: "9:16 · 约 60 秒", Aspect: "9:16", Platform: "douyin", Duration: 60},
		{ID: "xhs", Name: "小红书竖屏", Hint: "9:16 · 约 60 秒", Aspect: "9:16", Platform: "xhs", Duration: 60},
		{ID: "channels", Name: "视频号", Hint: "9:16 · 约 60 秒", Aspect: "9:16", Platform: "channels", Duration: 60},
		{ID: "bilibili", Name: "B 站横屏", Hint: "16:9 · 约 3 分钟", Aspect: "16:9", Platform: "bilibili", Duration: 180},
		{ID: "landscape", Name: "横屏讲解", Hint: "16:9 · 约 60 秒", Aspect: "16:9", Platform: "generic", Duration: 60},
		{ID: "square", Name: "方形", Hint: "1:1 · 约 30 秒", Aspect: "1:1", Platform: "xhs", Duration: 30},
	}
}

// StudioTemplates 返回内置的开拍模板。
func StudioTemplates() []StudioTemplate {
	return []StudioTemplate{
		{ID: "explainer", Title: "知识讲解", Hint: "钩子→三点→收束", PresetID: "douyin-shorts", Style: "paper", CharacterID: "narrator", Platform: "douyin", Tone: "professional", Tags: []string{"explainer", "tutorial"}},
		{ID: "ugc-hook", Title: "UGC 钩子", Hint: "前 3 秒画面", PresetID: "douyin-shorts", Style: "clean-ugc", CharacterID: "presenter", Platform: "douyin", Tone: "energetic", Tags: []string{"ugc"}},
		{ID: "product", Title: "产品特写", Hint: "痛点→演示→CTA", PresetID: "xhs", Style: "3d", CharacterID: "reviewer", Platform: "xhs", Tone: "natural", Tags: []string{"product", "ad"}},
		{ID: "news-take", Title: "热点表态", Hint: "热榜一事一观点", PresetID: "douyin-shorts", Style: "clean-ugc", CharacterID: "presenter", Platform: "douyin", Tone: "storytelling", Tags: []string{"news"}},
		{ID: "story", Title: "微故事", Hint: "人物连续外形", PresetID: "landscape", Style: "cinematic", CharacterID: "cast", Platform: "bilibili", Tone: "storytelling", Tags: []string{"cinematic", "story"}},
		{ID: "howto", Title: "三步教程", Hint: "桌面手作", PresetID: "xhs", Style: "clean-ugc", CharacterID: "maker", Platform: "xhs", Tone: "professional", Tags: []string{"tutorial"}},
	}
}

// LookupStudioCharacter 按编号找角色。找不到时第二个结果是假。
// id 去掉首尾空白后与 StudioCharacters 各项的 ID 比较。
func LookupStudioCharacter(id string) (StudioCharacter, bool) {
	id = strings.TrimSpace(id)
	for _, c := range StudioCharacters() {
		if c.ID == id {
			return c, true
		}
	}
	return StudioCharacter{}, false
}

// LookupStudioStyle 按编号找风格。找不到时第二个结果是假。
// id 去掉首尾空白后与 StudioStyles 各项的 ID 比较。
func LookupStudioStyle(id string) (StudioStyle, bool) {
	id = strings.TrimSpace(id)
	for _, s := range StudioStyles() {
		if s.ID == id {
			return s, true
		}
	}
	return StudioStyle{}, false
}

// LookupStudioPreset 按编号找预设。找不到时第二个结果是假。
// id 去掉首尾空白后与 StudioPresets 各项的 ID 比较。
func LookupStudioPreset(id string) (StudioPreset, bool) {
	id = strings.TrimSpace(id)
	for _, p := range StudioPresets() {
		if p.ID == id {
			return p, true
		}
	}
	return StudioPreset{}, false
}

// LookupStudioTemplate 按编号找模板。找不到时第二个结果是假。
// id 去掉首尾空白后与 StudioTemplates 各项的 ID 比较。
func LookupStudioTemplate(id string) (StudioTemplate, bool) {
	id = strings.TrimSpace(id)
	for _, t := range StudioTemplates() {
		if t.ID == id {
			return t, true
		}
	}
	return StudioTemplate{}, false
}

// DefaultStudioIdentity 用口播主持和干净 UGC 拼一份默认身份。
func DefaultStudioIdentity() StudioIdentity {
	c, _ := LookupStudioCharacter("presenter")
	s, _ := LookupStudioStyle("clean-ugc")
	return StudioIdentity{
		CharacterID: c.ID, StyleID: s.ID, Name: c.Name,
		Preserve: c.Preserve + "; " + s.Contract,
		Prohibit: c.Prohibit + "; " + s.Forbid,
	}
}

// presetIDForAspect 按画幅挑预设。16:9 用横屏讲解，1:1 用方形，其余用抖音竖屏。
// aspect 传给 normalizeAspect，结果为 16:9 时返回 landscape，为 1:1 时返回 square，其余返回 douyin-shorts。
func presetIDForAspect(aspect string) string {
	switch normalizeAspect(aspect) {
	case "16:9":
		return "landscape"
	case "1:1":
		return "square"
	default:
		return "douyin-shorts"
	}
}

// StudioCatalog 把角色、风格、预设、模板、声音、平台和语气拼成一份目录。
func StudioCatalog() map[string]any {
	return map[string]any{
		"characters": StudioCharacters(),
		"styles":     StudioStyles(),
		"presets":    StudioPresets(),
		"templates":  StudioTemplates(),
		"voices":     StudioVoices(),
		"platforms":  []string{"douyin", "xhs", "channels", "bilibili", "kuaishou", "zhihu", "generic"},
		"tones":      []string{"natural", "professional", "energetic", "storytelling"},
	}
}

// speechCatalogRoute 返回现在配音会用的声音目录和厂商名。有语音连接时是它的目录；没有连接但本机装了 edge-tts 时是 edge；都没有返回空串。
func (e *Engine) speechCatalogRoute() (string, string) {
	if c, key, ok := e.activeSpeech(); ok {
		call, _ := prepareSpeechCall(c, key, "", 1)
		return call.Catalog, speechVendorNames[call.Catalog]
	}
	if edgeTTSAvailable() {
		return "edge", speechVendorNames["edge"]
	}
	return "", ""
}

// StudioCatalogLive 是 StudioCatalog 加上现在配音真能用的声音：voices 换成当前语音接口的目录，speech 写明会用哪家。
// 还没有任何语音时 voices 保持默认目录，speech 的 route 为空，界面据此提示去设置。
func (e *Engine) StudioCatalogLive() map[string]any {
	cat := StudioCatalog()
	route, vendor := e.speechCatalogRoute()
	if route != "" {
		cat["voices"] = speechVoiceRows(route)
	}
	cat["speech"] = map[string]any{"route": route, "vendor": vendor}
	return cat
}

// voicePreviewLine 是试听用的一句话。
const voicePreviewLine = "你好，我来给这条短片配音。听听这个声音合不合适。"

// PreviewVoice 用这个声音配一句试听，返回音频地址、实际用的声音和厂商。同一家同一个声音试听过就直接用上次的，不再花钱。
// voice 是界面上选的声音 id，会换成当前语音接口认得的声音。
func (e *Engine) PreviewVoice(voice string) (map[string]any, error) {
	route, _ := e.speechCatalogRoute()
	if route == "" {
		return nil, fmt.Errorf("还没有能用的语音。到 设置 → 生成 里启用语音账号，或安装 edge-tts")
	}
	v := resolveSpeechVoice(route, voice)
	cacheKey := route + "|" + v.ID
	if h, ok := e.voicePreviews.Load(cacheKey); ok {
		if hash, _ := h.(string); hash != "" && e.casFile(hash) != "" {
			return map[string]any{"hash": hash, "url": e.MediaURL(hash), "voice": v.ID, "name": v.Name, "vendor": speechVendorNames[route]}, nil
		}
	}
	out, err := e.speakAudio(voicePreviewLine, v.ID, 1)
	if err != nil {
		return nil, err
	}
	hash, err := e.PutBytes(out.Audio)
	if err != nil {
		return nil, err
	}
	if out.Engine == "cloud" || route == "edge" {
		e.voicePreviews.Store(cacheKey, hash)
	}
	return map[string]any{"hash": hash, "url": e.MediaURL(hash), "voice": out.Voice.ID, "name": out.Voice.Name, "vendor": out.Vendor}, nil
}

// StudioVoices 返回还没有语音接口时的默认声音名字。
func StudioVoices() []map[string]string {
	return []map[string]string{
		{"id": "alloy", "name": "Alloy"},
		{"id": "coral", "name": "Coral"},
		{"id": "echo", "name": "Echo"},
		{"id": "ash", "name": "Ash"},
		{"id": "verse", "name": "Verse"},
		{"id": "shimmer", "name": "Shimmer"},
		{"id": "marin", "name": "Marin"},
		{"id": "cedar", "name": "Cedar"},
	}
}
