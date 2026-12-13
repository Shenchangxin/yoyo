package localmodels

import (
	"encoding/json"
	"fmt"
	"strings"
)

const statusSchema = "localmodels.library-status/v1"

var (
	engines     = map[string]bool{"llama.cpp": true, "polystrata": true, "strata": true}
	offloadMode = map[string]bool{"gpu_resident": true, "hybrid_gpu_ram": true, "unified": true, "cpu": true}
	quantMethod = map[string]bool{"gsq_rco": true, "unsloth_dynamic": true, "qat": true, "mlx": true, "standard": true}
	engineShown = map[string]bool{"llama.cpp": true, "PolyStrata": true, "Strata": true, "MLX": true}
)

// View 是给设置页的一份快照。钥匙不在这里。
// Rev 每生成一份快照就加一。界面丢掉编号更小的迟到响应，避免启动中的状态被更早的「未运行」盖回去。
type View struct {
	Rev         int64   `json:"rev,omitempty"`
	Available   bool    `json:"available"`
	Reason      string  `json:"reason,omitempty"`
	Detail      string  `json:"detail,omitempty"`
	ToolVersion string  `json:"tool_version,omitempty"`
	Kit         KitView `json:"kit"`
	Host        *Host   `json:"host,omitempty"`
	Models      []Model `json:"models"`
}

// KitView 是工具包本身的状态，和某一颗模型分开。
// Phase 在下载中是 download、verify 或 extract。Path 是工具包目录。
type KitView struct {
	State          string `json:"state"`
	Phase          string `json:"phase,omitempty"`
	Name           string `json:"name,omitempty"`
	Engines        string `json:"engines,omitempty"`
	Source         string `json:"source,omitempty"`
	Detail         string `json:"detail,omitempty"`
	Version        string `json:"version,omitempty"`
	PinnedVersion  string `json:"pinned_version,omitempty"`
	Outdated       bool   `json:"outdated,omitempty"`
	Path           string `json:"path,omitempty"`
	BytesDone      int64  `json:"bytes_done,omitempty"`
	BytesTotal     int64  `json:"bytes_total,omitempty"`
	BytesPerSecond int64  `json:"bytes_per_second,omitempty"`
}

// Host 是工具包量过的这台机器。RAM 和显存余量用来解释为什么某颗模型放得下。
type Host struct {
	Platform string `json:"platform"`
	Arch     string `json:"arch"`
	RAMTotal uint64 `json:"ram_total_bytes"`
	DiskFree uint64 `json:"disk_free_bytes"`
	GPUs     []GPU  `json:"gpus"`
}

// GPU 是一块显卡的名字、容量和当前空闲。
type GPU struct {
	Index      int    `json:"index"`
	Name       string `json:"name"`
	TotalBytes uint64 `json:"total_bytes"`
	FreeBytes  uint64 `json:"free_bytes"`
}

// Unavailable 是工具包说一颗模型在这台电脑上下载不了的原因。
// Code 之外的字段只在对应的原因下才有值。GPUVendor 只在 GPU_UNSUPPORTED 下出现，
// 取值是 amd、intel、none 或 unknown。none 表示没有找到任何显卡。
type Unavailable struct {
	Code             string   `json:"code"`
	GPUVendor        string   `json:"gpu_vendor,omitempty"`
	MemoryKind       string   `json:"memory_kind,omitempty"`
	NeedBytes        uint64   `json:"need_bytes,omitempty"`
	HaveBytes        uint64   `json:"have_bytes,omitempty"`
	RequiredCUDA     string   `json:"required_cuda,omitempty"`
	DetectedCUDA     string   `json:"detected_cuda,omitempty"`
	DriverVersion    string   `json:"driver_version,omitempty"`
	MissingLibraries []string `json:"missing_libraries,omitempty"`
	RequiredGlibc    string   `json:"required_glibc,omitempty"`
	DetectedGlibc    string   `json:"detected_glibc,omitempty"`
}

// Model 是目录里的一颗聊天模型。
type Model struct {
	ID                string  `json:"id"`
	Name              string  `json:"name"`
	DisplayName       string  `json:"display_name,omitempty"`
	Engine            string  `json:"engine,omitempty"`
	EngineLabel       string  `json:"engine_label,omitempty"`
	EngineDisplayName string  `json:"engine_display_name,omitempty"`
	OffloadMode       string  `json:"offload_mode,omitempty"`
	Quant             string  `json:"quant,omitempty"`
	QuantMethod       string  `json:"quant_method,omitempty"`
	State             string  `json:"state"`
	FitsNow           *bool   `json:"fits_now,omitempty"`
	BestForHost       bool    `json:"best_for_host,omitempty"`
	SuitabilityRank   int     `json:"suitability_rank,omitempty"`
	EstimatedTPS      float64 `json:"estimated_tokens_per_second,omitempty"`
	Recommended       bool    `json:"recommended"`
	ContextTokens     uint64  `json:"context_tokens"`
	DownloadBytes     uint64  `json:"download_bytes"`
	MemoryBytes       uint64  `json:"memory_bytes"`
	Progress          float64 `json:"progress,omitempty"`
	DoneBytes         int64   `json:"done_bytes,omitempty"`
	TotalBytes        int64   `json:"total_bytes,omitempty"`
	BytesPerSecond    int64   `json:"bytes_per_second,omitempty"`
	Phase             string  `json:"phase,omitempty"`
	Step              string  `json:"step,omitempty"`
	Source            string  `json:"source,omitempty"`
	ErrorCode         string  `json:"error_code,omitempty"`
	ErrorDetail       string  `json:"error_detail,omitempty"`
	ServedModel       string  `json:"served_model,omitempty"`
	BaseURL           string  `json:"base_url,omitempty"`
	// Downloadable 和 Unavailable 来自工具包的 availability。Unavailable 只在这颗模型不能下载时有值。
	Downloadable *bool        `json:"downloadable,omitempty"`
	Unavailable  *Unavailable `json:"unavailable,omitempty"`
	// APIKeyFile 是工具包写下的钥匙文件。不发给界面。
	APIKeyFile string `json:"-"`
}

// Ready 是已经探活、可以投影成聊天连接的模型。APIKey 只留在进程里。
type Ready struct {
	LibraryID     string
	Name          string
	ServedModel   string
	BaseURL       string
	APIKey        string
	ContextTokens int
}

// ParseStatus 把 library status 的 JSON 收成模型和主机。schema 不对或没有 host 时整份拒绝。
// 不认识的引擎、卸载模式和量化方法只丢掉该字段。
func ParseStatus(raw []byte) (toolVersion string, host *Host, models []Model, keys map[string]string, err error) {
	raw = lastJSONObject(raw)
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		return "", nil, nil, nil, fmt.Errorf("decode library status: %w", err)
	}
	if str(doc["schema"]) != statusSchema {
		return "", nil, nil, nil, fmt.Errorf("library status schema is %q", str(doc["schema"]))
	}
	hostRaw, _ := doc["host"].(map[string]any)
	if hostRaw == nil {
		return "", nil, nil, nil, fmt.Errorf("library status has no host")
	}
	host = &Host{
		Platform: str(hostRaw["platform"]), Arch: normalizeArch(str(hostRaw["arch"])),
		RAMTotal: u64(hostRaw["ram_total_bytes"]), DiskFree: u64(hostRaw["disk_free_bytes"]),
	}
	if gpus, ok := hostRaw["gpus"].([]any); ok {
		for _, item := range gpus {
			row, _ := item.(map[string]any)
			if row == nil {
				continue
			}
			host.GPUs = append(host.GPUs, GPU{
				Index:      int(num(row["index"])),
				Name:       str(row["name"]),
				TotalBytes: u64(row["total_bytes"]),
				FreeBytes:  u64(row["free_bytes"]),
			})
		}
	}
	if host.GPUs == nil {
		host.GPUs = []GPU{}
	}
	keys = map[string]string{}
	rows, _ := doc["models"].([]any)
	for _, item := range rows {
		row, _ := item.(map[string]any)
		if row == nil || !ValidModelID(str(row["id"])) {
			continue
		}
		model := modelFrom(row)
		models = append(models, model)
		if key := apiKey(row); key != "" {
			keys[model.ID] = key
		}
	}
	if models == nil {
		models = []Model{}
	}
	return str(doc["tool_version"]), host, models, keys, nil
}

func modelFrom(row map[string]any) Model {
	engine := str(row["engine"])
	if !engines[engine] {
		engine = ""
	}
	offload := str(row["offload_mode"])
	if !offloadMode[offload] {
		offload = ""
	}
	quant := str(row["quant_method"])
	if !quantMethod[quant] {
		quant = ""
	}
	shown := str(row["engine_display_name"])
	if !engineShown[shown] {
		shown = ""
	}
	endpoint, _ := row["endpoint"].(map[string]any)
	spec, _ := row["pi_spec"].(map[string]any)
	served := first(str(mapGet(endpoint, "gateway_model")), str(mapGet(endpoint, "model")), str(mapGet(spec, "model")))
	base := first(str(mapGet(endpoint, "base_url")), str(mapGet(spec, "base_url")))
	name := str(row["name"])
	display := str(row["display_name"])
	model := Model{
		ID:                str(row["id"]),
		Name:              name,
		DisplayName:       display,
		Engine:            engine,
		EngineLabel:       str(row["engine_label"]),
		EngineDisplayName: shown,
		OffloadMode:       offload,
		Quant:             str(row["quant"]),
		QuantMethod:       quant,
		State:             str(row["state"]),
		BestForHost:       boolean(row["best_for_host"]),
		SuitabilityRank:   positiveInt(row["suitability_rank"]),
		EstimatedTPS:      positiveFloat(row["estimated_tokens_per_second"]),
		Recommended:       boolean(row["recommended"]),
		ContextTokens:     u64(firstNum(row["context_tokens"], mapGet(spec, "context_tokens"))),
		DownloadBytes:     u64(row["download_bytes"]),
		MemoryBytes:       u64(row["memory_bytes"]),
		ServedModel:       served,
		BaseURL:           strings.TrimRight(base, "/"),
		APIKeyFile:        first(str(mapGet(endpoint, "api_key_file")), str(mapGet(spec, "api_key_file"))),
	}
	if v, ok := row["fits_now"].(bool); ok {
		model.FitsNow = &v
	}
	if avail, ok := row["availability"].(map[string]any); ok {
		model.Downloadable, model.Unavailable = availabilityFrom(avail)
	}
	if errRow, ok := row["error"].(map[string]any); ok {
		model.ErrorCode = str(errRow["code"])
		model.ErrorDetail = first(str(errRow["detail"]), str(errRow["message"]))
	}
	if model.ErrorCode == "" {
		model.ErrorCode = str(row["error_code"])
	}
	if model.ServedModel == "" {
		model.ServedModel = model.ID
	}
	if model.State == "" {
		model.State = "absent"
	}
	return model
}

var (
	unavailableCodes = map[string]bool{
		"MEMORY_INSUFFICIENT": true, "DISK_INSUFFICIENT": true, "PLATFORM_UNSUPPORTED": true,
		"GPU_UNSUPPORTED": true, "DRIVER_UPDATE_REQUIRED": true, "RUNTIME_DEPENDENCY_MISSING": true,
	}
	gpuVendors  = map[string]bool{"amd": true, "intel": true, "none": true, "unknown": true}
	memoryKinds = map[string]bool{"vram": true, "ram": true, "unified": true}
)

// maxMissingLibraries 是界面最多展示的缺失系统库个数。
const maxMissingLibraries = 16

// availabilityFrom 读一颗模型的 availability。没有 downloadable 字段时两个结果都为空。
// 可以下载时不带原因。不认识的原因码收成 UNAVAILABLE，不认识的显卡厂商和内存种类只丢掉该字段。
func availabilityFrom(row map[string]any) (*bool, *Unavailable) {
	downloadable, has := row["downloadable"].(bool)
	if !has {
		return nil, nil
	}
	if downloadable {
		return &downloadable, nil
	}
	raw, _ := row["reason"].(map[string]any)
	code := str(raw["code"])
	if !unavailableCodes[code] {
		code = "UNAVAILABLE"
	}
	out := &Unavailable{
		Code:          code,
		NeedBytes:     u64(raw["need_bytes"]),
		HaveBytes:     u64(raw["have_bytes"]),
		RequiredCUDA:  clip(str(raw["required_cuda"]), 32),
		DetectedCUDA:  clip(str(raw["detected_cuda"]), 32),
		DriverVersion: clip(str(raw["driver_version"]), 64),
		RequiredGlibc: clip(str(raw["required_glibc"]), 32),
		DetectedGlibc: clip(str(raw["detected_glibc"]), 32),
	}
	if vendor := str(raw["gpu_vendor"]); gpuVendors[vendor] {
		out.GPUVendor = vendor
	}
	if kind := str(raw["memory_kind"]); memoryKinds[kind] {
		out.MemoryKind = kind
	}
	libs, _ := raw["missing_libraries"].([]any)
	for _, item := range libs {
		name := clip(str(item), 64)
		if name == "" || containsString(out.MissingLibraries, name) {
			continue
		}
		out.MissingLibraries = append(out.MissingLibraries, name)
		if len(out.MissingLibraries) == maxMissingLibraries {
			break
		}
	}
	return &downloadable, out
}

func containsString(list []string, want string) bool {
	for _, item := range list {
		if item == want {
			return true
		}
	}
	return false
}

func apiKey(row map[string]any) string {
	endpoint, _ := row["endpoint"].(map[string]any)
	spec, _ := row["pi_spec"].(map[string]any)
	return first(str(mapGet(endpoint, "api_key")), str(mapGet(spec, "api_key")))
}

func mapGet(row map[string]any, key string) any {
	if row == nil {
		return nil
	}
	return row[key]
}

func str(v any) string {
	s, _ := v.(string)
	return strings.TrimSpace(s)
}

func boolean(v any) bool {
	b, _ := v.(bool)
	return b
}

func num(v any) float64 {
	switch n := v.(type) {
	case float64:
		return n
	case json.Number:
		f, _ := n.Float64()
		return f
	default:
		return 0
	}
}

func u64(v any) uint64 {
	n := num(v)
	if n <= 0 {
		return 0
	}
	return uint64(n)
}

func firstNum(values ...any) any {
	for _, v := range values {
		if num(v) > 0 {
			return v
		}
	}
	return nil
}

func clip(s string, n int) string {
	if n <= 0 || len(s) <= n {
		return s
	}
	return s[:n]
}

func first(values ...string) string {
	for _, v := range values {
		if strings.TrimSpace(v) != "" {
			return strings.TrimSpace(v)
		}
	}
	return ""
}

func positiveInt(v any) int {
	n := num(v)
	if n < 1 || n > 1_000_000 {
		return 0
	}
	return int(n)
}

func positiveFloat(v any) float64 {
	n := num(v)
	if n <= 0 {
		return 0
	}
	return n
}

// lastJSONObject 取输出里最后一个完整的顶层 JSON 对象。嵌在它里面的对象不算。
// 工具包有时会先打一行日志，甚至带一个无关的小对象。
func lastJSONObject(raw []byte) []byte {
	s := string(raw)
	var best []byte
	bestAt := -1
	for i := 0; i < len(s); i++ {
		if s[i] != '{' {
			continue
		}
		if best != nil && i > bestAt && i < bestAt+len(best) {
			continue
		}
		dec := json.NewDecoder(strings.NewReader(s[i:]))
		var msg json.RawMessage
		if dec.Decode(&msg) != nil {
			continue
		}
		best = append([]byte(nil), msg...)
		bestAt = i
	}
	if best == nil {
		return raw
	}
	return best
}

func normalizeArch(arch string) string {
	switch arch {
	case "amd64":
		return "x86_64"
	case "aarch64":
		return "arm64"
	default:
		return arch
	}
}
