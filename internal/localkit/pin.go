// Package localkit 准备 Linger 的 localmodels 工具包。
// 工具包里带 llama.cpp、PolyStrata 和 Strata，以及一份不依赖系统 Python 的解释器。
// 本包只校验并解开这份工具包。模型目录、下载和加载在 localmodels。
package localkit

import "fmt"

// Version 是钉死的工具包版本，与 Linger Desktop 分发清单里的 0.1.0-dev.111 相同。
const Version = "0.1.0-dev.111"

// EngineLabel 是这一份工具包里的推理引擎。界面用它告诉用户正在下载什么。
const EngineLabel = "llama.cpp · PolyStrata · Strata"

// Pin 是某一个平台的工具包地址和校验值。Bytes 是归档的上限，多一个字节就拒绝。
type Pin struct {
	GOOS     string
	GOARCH   string
	URLs     []string
	SHA256   string
	Bytes    int64
	Manifest string
}

// ErrUnsupported 表示这个操作系统和架构没有钉死的工具包。
type ErrUnsupported struct {
	GOOS   string
	GOARCH string
}

func (e ErrUnsupported) Error() string {
	return fmt.Sprintf("localmodels kit is not pinned for %s/%s", e.GOOS, e.GOARCH)
}

// PinFor 返回该平台的工具包。地址顺序和校验值来自 Linger 的 desktop/distribution。
// 先试 releases.heylinger.com，再试 npm，再试 npmmirror。
func PinFor(goos, goarch string) (Pin, error) {
	switch goos + "/" + goarch {
	case "windows/amd64":
		return Pin{
			GOOS: goos, GOARCH: goarch,
			URLs: []string{
				"https://releases.heylinger.com/cli/localmodels/0.1.0.dev111/win32-x64.tgz",
				"https://registry.npmjs.org/@simplexai/localmodels-win32-x64/-/localmodels-win32-x64-0.1.0-dev.111.tgz",
				"https://cdn.npmmirror.com/packages/@simplexai/localmodels-win32-x64/0.1.0-dev.111/localmodels-win32-x64-0.1.0-dev.111.tgz",
			},
			SHA256:   "a60ca71911ebf99f036f9d0e7259c8dee35fb913fbbdf95dcdba2333dfb3ba98",
			Bytes:    23494067,
			Manifest: "3080ab5a483c3d061e0e81117e3673ff73bb91624151e325d8f5f6836301df5c",
		}, nil
	case "darwin/arm64":
		return Pin{
			GOOS: goos, GOARCH: goarch,
			URLs: []string{
				"https://releases.heylinger.com/cli/localmodels/0.1.0.dev111/darwin-arm64.tgz",
				"https://registry.npmjs.org/@simplexai/localmodels-darwin-arm64/-/localmodels-darwin-arm64-0.1.0-dev.111.tgz",
				"https://cdn.npmmirror.com/packages/@simplexai/localmodels-darwin-arm64/0.1.0-dev.111/localmodels-darwin-arm64-0.1.0-dev.111.tgz",
			},
			SHA256:   "8fbc1d17e3cda47af3cda44aedbe090a717885f8840340eb1622afcadc71c541",
			Bytes:    15257148,
			Manifest: "dba88a28064004c3e06ace461447770744bc8f7d73a849448a7a0cbd7f3e9e1f",
		}, nil
	default:
		return Pin{}, ErrUnsupported{GOOS: goos, GOARCH: goarch}
	}
}
