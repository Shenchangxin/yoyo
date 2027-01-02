// Package localkit 准备 Linger 的 localmodels 工具包。
// 0.2.0 起工具包和 Python 运行时分成两份归档。当前钉死的是 Linger Desktop 分发清单里的 0.2.10rc6。
// 本包只校验并解开这两份归档。模型目录、下载和加载在 localmodels。
package localkit

import "fmt"

// Version 是钉死的工具包版本，与 Linger Desktop 分发清单里的 localmodelsTool.version 相同。
const Version = "0.2.10rc6"

// EngineLabel 是这一份工具包里的推理引擎。界面用它告诉用户正在下载什么。
const EngineLabel = "llama.cpp · PolyStrata · Strata"

// Pin 是某一个平台的工具包地址和校验值。Bytes 是工具包归档的上限，多一个字节就拒绝。
// Runtime 非空时，Python 在另一份归档里，不在工具包里。
type Pin struct {
	GOOS     string
	GOARCH   string
	URLs     []string
	SHA256   string
	Bytes    int64
	Manifest string
	Runtime  Runtime
}

// Runtime 是拆出去的 Python。Python 是运行时目录里的相对路径。
type Runtime struct {
	Version  string
	Package  string
	URLs     []string
	SHA256   string
	Bytes    int64
	Manifest string
	Python   string
}

// DownloadBytes 是工具包和 Python 运行时加在一起的字节数。没有运行时时只算工具包。
func (p Pin) DownloadBytes() int64 {
	n := p.Bytes
	if p.Runtime.SHA256 != "" {
		n += p.Runtime.Bytes
	}
	return n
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
				"https://releases.heylinger.com/cli/localmodels/0.2.10rc6/win32-x64.tgz",
				"https://registry.npmjs.org/@simplexai/localmodels-win32-x64/-/localmodels-win32-x64-0.2.10-rc.6.tgz",
				"https://cdn.npmmirror.com/packages/@simplexai/localmodels-win32-x64/0.2.10-rc.6/localmodels-win32-x64-0.2.10-rc.6.tgz",
			},
			SHA256:   "4a4645db41f1a2c7197e5d59fbdf98f5ffcf3aff5d9b99bd45d7ed5260d4ae8d",
			Bytes:    2868458,
			Manifest: "2a97acc9aeb1fdfb56dfe39ca9ae3c747a96fd37a5e7fdd87ab872f0c343a007",
			Runtime: Runtime{
				Version: "3.12.16-r20261026.hd8863e436db8",
				Package: "@simplexai/localmodels-python-win32-x64",
				URLs: []string{
					"https://releases.heylinger.com/cli/localmodels/python/3.12.16-r20261026.hd8863e436db8/win32-x64.tgz",
					"https://registry.npmjs.org/@simplexai/localmodels-python-win32-x64/-/localmodels-python-win32-x64-3.12.16-r20261026.hd8863e436db8.tgz",
					"https://cdn.npmmirror.com/packages/@simplexai/localmodels-python-win32-x64/3.12.16-r20261026.hd8863e436db8/localmodels-python-win32-x64-3.12.16-r20261026.hd8863e436db8.tgz",
				},
				SHA256:   "dca6c27739f09ecc32873c6931e6079d3481ff0aef2c1d384b918c5d1dbd50c4",
				Bytes:    11460639,
				Manifest: "254b07445ced23c9ebea3f4777145ca3c47aa53ec900a4fdd3eeac93307dfbe8",
				Python:   "python/python.exe",
			},
		}, nil
	case "darwin/arm64":
		return Pin{
			GOOS: goos, GOARCH: goarch,
			URLs: []string{
				"https://releases.heylinger.com/cli/localmodels/0.2.10rc6/darwin-arm64.tgz",
				"https://registry.npmjs.org/@simplexai/localmodels-darwin-arm64/-/localmodels-darwin-arm64-0.2.10-rc.6.tgz",
				"https://cdn.npmmirror.com/packages/@simplexai/localmodels-darwin-arm64/0.2.10-rc.6/localmodels-darwin-arm64-0.2.10-rc.6.tgz",
			},
			SHA256:   "b6ac53f03bf0cf76369f88e71dc6a03fa738efe63eb5a520c93e32a7bc57b6dc",
			Bytes:    2868462,
			Manifest: "0ead79775e6ab4882e9a9da37112498cb62993eb1f25b9ed0afc4aa6ba2cfa54",
			Runtime: Runtime{
				Version: "3.12.16-r20261026.h82f48b18154f",
				Package: "@simplexai/localmodels-python-darwin-arm64",
				URLs: []string{
					"https://releases.heylinger.com/cli/localmodels/python/3.12.16-r20261026.h82f48b18154f/darwin-arm64.tgz",
					"https://registry.npmjs.org/@simplexai/localmodels-python-darwin-arm64/-/localmodels-python-darwin-arm64-3.12.16-r20261026.h82f48b18154f.tgz",
					"https://cdn.npmmirror.com/packages/@simplexai/localmodels-python-darwin-arm64/3.12.16-r20261026.h82f48b18154f/localmodels-python-darwin-arm64-3.12.16-r20261026.h82f48b18154f.tgz",
				},
				SHA256:   "cc6c29d6a057dc1bbad229fd65671d3736f2bbac39a2edd5ca1f6347679912a7",
				Bytes:    11374357,
				Manifest: "9f140e7f633bf42f061dd0f15eb50ab4e534c3aa350390f029445aded4d7f09d",
				Python:   "python/bin/python3.12",
			},
		}, nil
	case "linux/amd64":
		return Pin{
			GOOS: goos, GOARCH: goarch,
			URLs: []string{
				"https://releases.heylinger.com/cli/localmodels/0.2.10rc6/linux-x64.tgz",
				"https://registry.npmjs.org/@simplexai/localmodels-linux-x64/-/localmodels-linux-x64-0.2.10-rc.6.tgz",
				"https://cdn.npmmirror.com/packages/@simplexai/localmodels-linux-x64/0.2.10-rc.6/localmodels-linux-x64-0.2.10-rc.6.tgz",
			},
			SHA256:   "ca3303df99ad6f036f4fcee42b1d419fc9aca4a7743b790f507689b3b0f13c27",
			Bytes:    2868453,
			Manifest: "b8eddb37bcff60b854c30b7b4444bc3d88fed6e33467eeddcd8a66a2f7cdd66f",
			Runtime: Runtime{
				Version: "3.12.16-r20261026.h95d6e95f601e",
				Package: "@simplexai/localmodels-python-linux-x64",
				URLs: []string{
					"https://releases.heylinger.com/cli/localmodels/python/3.12.16-r20261026.h95d6e95f601e/linux-x64.tgz",
					"https://registry.npmjs.org/@simplexai/localmodels-python-linux-x64/-/localmodels-python-linux-x64-3.12.16-r20261026.h95d6e95f601e.tgz",
					"https://cdn.npmmirror.com/packages/@simplexai/localmodels-python-linux-x64/3.12.16-r20261026.h95d6e95f601e/localmodels-python-linux-x64-3.12.16-r20261026.h95d6e95f601e.tgz",
				},
				SHA256:   "b60f6e3da0e78a5314a11a4f5f2081d407a07dae49da294b34ac2b33518edc0d",
				Bytes:    15702527,
				Manifest: "3addfa618a2a791f5d18e77ba529d9cb08c891d49b89815e63f23f123846ad4c",
				Python:   "python/bin/python3.12",
			},
		}, nil
	default:
		return Pin{}, ErrUnsupported{GOOS: goos, GOARCH: goarch}
	}
}
