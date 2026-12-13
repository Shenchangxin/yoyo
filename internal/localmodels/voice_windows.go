//go:build windows

package localmodels

import (
	"bytes"
	"os"
	"path/filepath"
)

// Windows 自带的 onnxruntime.dll 比工具包里的旧。语音进程先按绝对路径加载工具包自己的那一份，
// 否则 sherpa 和 onnxruntime 会绑到 System32 里的旧库，听写和朗读起不来。
const voiceSiteCustomize = `import ctypes, os, sys
if sys.platform == "win32":
    for _p in list(sys.path):
        if not _p:
            continue
        for _rel in (("sherpa_onnx", "lib", "onnxruntime.dll"), ("onnxruntime", "capi", "onnxruntime.dll")):
            _d = os.path.join(_p, *_rel)
            if os.path.isfile(_d):
                try:
                    if hasattr(os, "add_dll_directory"):
                        os.add_dll_directory(os.path.dirname(_d))
                    ctypes.WinDLL(_d)
                except OSError:
                    pass
                break
`

const voiceSherpaPth = "import ctypes, os, sys; _d = os.path.join(sys.prefix, \"Lib\", \"site-packages\", \"sherpa_onnx\", \"lib\", \"onnxruntime.dll\"); (ctypes.WinDLL(_d) if (sys.platform == \"win32\" and os.path.isfile(_d)) else None)\n"

const voiceOrtCapiPth = "import ctypes, os, sys; _d = os.path.join(sys.prefix, \"Lib\", \"site-packages\", \"onnxruntime\", \"capi\", \"onnxruntime.dll\"); ((os.add_dll_directory(os.path.dirname(_d)) if hasattr(os, \"add_dll_directory\") else None), ctypes.WinDLL(_d)) if (sys.platform == \"win32\" and os.path.isfile(_d)) else None\n"

type voiceFrontend struct {
	name    string
	pthName string
	content string
}

var voiceFrontends = []voiceFrontend{
	{name: "speech-sv", pthName: "_linger_sherpa_ort_preload.pth", content: voiceSherpaPth},
	{name: "tts-kokoro", pthName: "_linger_sherpa_ort_preload.pth", content: voiceSherpaPth},
	{name: "tts-moss", pthName: "_linger_ort_capi_preload.pth", content: voiceOrtCapiPth},
}

func ensureVoicePreload(root string) string {
	dir := filepath.Join(root, "state", "speech-preload")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		dir = ""
	} else {
		writeVoiceFile(filepath.Join(dir, "sitecustomize.py"), []byte(voiceSiteCustomize))
	}
	base := filepath.Join(root, "base", "frontends")
	for _, frontend := range voiceFrontends {
		site := filepath.Join(base, frontend.name, "Lib", "site-packages")
		info, err := os.Stat(site)
		if err != nil || !info.IsDir() {
			continue
		}
		writeVoiceFile(filepath.Join(site, frontend.pthName), []byte(frontend.content))
	}
	return dir
}

func writeVoiceFile(path string, content []byte) {
	if existing, err := os.ReadFile(path); err == nil && bytes.Equal(existing, content) {
		return
	}
	_ = os.WriteFile(path, content, 0o600)
}
