// main.go 把版本号写进 Windows、macOS 和 Linux 的打包元数据。不编译安装包。发布前调用。

package main

import (
	"bytes"
	"encoding/json"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"strings"
)

// main 去掉版本前的 v。连字符前的那段写入 Windows 的 file_version、plist 和 NSIS，并收成四段版本写入清单。完整版本写入 ProductVersion 和 nfpm。参数为空时以状态 2 退出。
func main() {
	if len(os.Args) < 2 || strings.TrimSpace(os.Args[1]) == "" {
		fmt.Fprintln(os.Stderr, "usage: stampversion <version>")
		os.Exit(2)
	}
	v := strings.TrimPrefix(strings.TrimSpace(os.Args[1]), "v")
	base := strings.SplitN(v, "-", 2)[0]
	asm := fourPart(base)

	if err := stampWindowsInfo("build/windows/info.json", v, base); err != nil {
		fatal(err)
	}
	if err := stampManifest("build/windows/wails.exe.manifest", asm); err != nil {
		fatal(err)
	}
	if err := stampPlist("build/darwin/Info.plist", base); err != nil {
		fatal(err)
	}
	if err := stampNFPM("build/linux/nfpm/nfpm.yaml", v); err != nil {
		fatal(err)
	}
	if err := stampNSIS("build/windows/nsis/wails_tools.nsh", base); err != nil {
		fatal(err)
	}
	fmt.Printf("stamped version %s (bundle %s, assembly %s)\n", v, base, asm)
}

// fatal 把错误写到标准错误并以状态 1 退出。
// err 写到标准错误，然后以状态 1 退出。
func fatal(err error) {
	fmt.Fprintln(os.Stderr, err)
	os.Exit(1)
}

// fourPart 把版本补到四段，不足的段填 0，多出的段丢掉。
// v 按点切开。不足 4 段时补 0，多于 4 段时只留前 4 段。
func fourPart(v string) string {
	p := strings.Split(v, ".")
	for len(p) < 4 {
		p = append(p, "0")
	}
	return strings.Join(p[:4], ".")
}

// windowsInfoLang 是 en-US（0x0409）。资源里的 0000 是中性语言，资源管理器不显示版本详情。
const windowsInfoLang = "0409"

// stampWindowsInfo 把文件版本写进 fixed 的 file_version，把产品版本写进 0409 的 ProductVersion。
// 块还在 0000 上时整块挪到 0409，并删掉 0000。path 先读再按 0o644 写回，末尾补一个换行。
// product 写入 0409 块的 ProductVersion。
// fileVer 写入 fixed 的 file_version。
func stampWindowsInfo(path, product, fileVer string) error {
	type infoJSON struct {
		Fixed map[string]string            `json:"fixed"`
		Info  map[string]map[string]string `json:"info"`
	}
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	var doc infoJSON
	if err := json.Unmarshal(b, &doc); err != nil {
		return err
	}
	if doc.Fixed == nil {
		doc.Fixed = map[string]string{}
	}
	doc.Fixed["file_version"] = fileVer
	if doc.Info == nil {
		doc.Info = map[string]map[string]string{}
	}
	block := doc.Info[windowsInfoLang]
	if block == nil {
		block = doc.Info["0000"]
	}
	if block == nil {
		block = map[string]string{}
	}
	block["ProductVersion"] = product
	delete(doc.Info, "0000")
	doc.Info[windowsInfoLang] = block
	out, err := json.MarshalIndent(doc, "", "\t")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(out, '\n'), 0o644)
}

// manifestIdentity 匹配清单里 assemblyIdentity 的 version。
// 只用它的第一处匹配：第一个是应用自己的，后面 dependency 里的 Common-Controls 等版本不能动。
var manifestIdentity = regexp.MustCompile(`(<assemblyIdentity\b[^>]*\bversion=")[^"]+(")`)

// stampManifest 替换应用自己的 assemblyIdentity 的 version。找不到则返回错误。
// path 先读。没匹配到时写进错误，内容有变化才按 0o644 写回，所以重复执行不会失败。
// asm 写进 assemblyIdentity 的 version 引号之间。
func stampManifest(path, asm string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	out, ok := replaceFirst(b, manifestIdentity, asm)
	if !ok {
		return fmt.Errorf("%s: assemblyIdentity version not found", path)
	}
	return writeIfChanged(path, b, out)
}

// replaceFirst 只把 re 第一次匹配的两个捕获组之间的内容换成 value。
// 没有匹配时第二个返回值为 false。值本来就相同时照样返回 true，所以重复执行不会误报找不到。
func replaceFirst(src []byte, re *regexp.Regexp, value string) ([]byte, bool) {
	loc := re.FindSubmatchIndex(src)
	if loc == nil {
		return src, false
	}
	out := make([]byte, 0, len(src)+len(value))
	out = append(out, src[:loc[3]]...)
	out = append(out, value...)
	out = append(out, src[loc[4]:]...)
	return out, true
}

// writeIfChanged 内容有变化才按 0o644 写回，没变化就不碰文件。
func writeIfChanged(path string, before, after []byte) error {
	if bytes.Equal(before, after) {
		return nil
	}
	return os.WriteFile(path, after, 0o644)
}

// stampPlist 替换 CFBundleShortVersionString 和 CFBundleVersion。任一键找不到则返回错误。
// path 先读。任一键没匹配到时写进错误，内容有变化才按 0o644 写回。
// ver 写进这两个键的 string 值。
func stampPlist(path, ver string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		return err
	}
	keys := []string{"CFBundleShortVersionString", "CFBundleVersion"}
	out := b
	for _, key := range keys {
		re := regexp.MustCompile(`(?s)(<key>` + regexp.QuoteMeta(key) + `</key>\s*<string>)[^<]+(</string>)`)
		next, ok := replaceFirst(out, re, ver)
		if !ok {
			return fmt.Errorf("%s: %s not found", path, key)
		}
		out = next
	}
	return writeIfChanged(path, b, out)
}

// stampNFPM 替换 version 字段。文件不存在时返回 nil。找不到该字段则返回错误。
// path 交给 os.ReadFile。不存在时返回 nil。没匹配到时写进错误。父目录按 0o755 创建后，内容有变化才写回。
func stampNFPM(path, ver string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	re := regexp.MustCompile(`(?m)(^version:\s*")[^"]*(")`)
	out, ok := replaceFirst(b, re, ver)
	if !ok {
		return fmt.Errorf("%s: version field not found", path)
	}
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	return writeIfChanged(path, b, out)
}

// stampNSIS 替换 INFO_PRODUCTVERSION。文件不存在时返回 nil。找不到则返回错误。
// path 交给 os.ReadFile。不存在时返回 nil。没匹配到时写进错误，内容有变化才按 0o644 写回。
// ver 写进 INFO_PRODUCTVERSION 的引号之间。
func stampNSIS(path, ver string) error {
	b, err := os.ReadFile(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil
		}
		return err
	}
	re := regexp.MustCompile(`(!define INFO_PRODUCTVERSION\s+")[^"]+(")`)
	out, ok := replaceFirst(b, re, ver)
	if !ok {
		return fmt.Errorf("%s: INFO_PRODUCTVERSION not found", path)
	}
	return writeIfChanged(path, b, out)
}
