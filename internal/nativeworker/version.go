// version.go 拥有原生工人的版本下限：Claude stream-json、Codex app-server、ZCode 协议，以及插话能力的版本门。
// 版本读不到或低于下限时不当成能走原生，调用方改走 ACP 或判定不能插话。

package nativeworker

import (
	"regexp"
	"strconv"
	"strings"
)

// 原生协议下限。低于这些版本时 Claude/Codex 仍走 ACP 适配器。
const (
	FloorClaude = "2.1.110"
	FloorCodex  = "0.100.0"
	FloorZcode  = "0.16.0"
)

var reVersion = regexp.MustCompile(`\d+\.\d+(?:\.\d+)?`)

// Kind 是一种原生协议。空串表示这项没有原生工人。
func Kind(id string) string {
	switch strings.ToLower(strings.TrimSpace(id)) {
	case "claude", "codex", "zcode":
		return strings.ToLower(strings.TrimSpace(id))
	default:
		return ""
	}
}

// Floor 返回这项走原生协议的最低版本。没有原生工人时为空。
func Floor(id string) string {
	switch Kind(id) {
	case "claude":
		return FloorClaude
	case "codex":
		return FloorCodex
	case "zcode":
		return FloorZcode
	default:
		return ""
	}
}

// Eligible 在版本达到原生下限时为真。版本为空或读不懂时为假。
func Eligible(id, version string) bool {
	floor := Floor(id)
	if floor == "" {
		return false
	}
	return atLeast(version, floor)
}

// CanSteer 在这项的原生工人能中途插话、且版本达到下限时为真。ZCode 不能插话。
func CanSteer(id, version string) bool {
	switch Kind(id) {
	case "claude":
		return atLeast(version, FloorClaude)
	case "codex":
		return atLeast(version, FloorCodex)
	default:
		return false
	}
}

// EligibleVersion 在 version 达到 floor 时为真。
func EligibleVersion(version, floor string) bool { return atLeast(version, floor) }

// ParseVersion 从 --version 输出里取第一段版本号。
func ParseVersion(out string) string {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		if v := reVersion.FindString(line); v != "" {
			return v
		}
	}
	return ""
}

func atLeast(version, floor string) bool {
	got := ParseVersion(version)
	if got == "" {
		got = strings.TrimSpace(version)
	}
	if got == "" || floor == "" {
		return false
	}
	return compareVersion(got, floor) >= 0
}

func compareVersion(a, b string) int {
	as, bs := strings.Split(a, "."), strings.Split(b, ".")
	for i := 0; i < len(as) || i < len(bs); i++ {
		var av, bv int
		if i < len(as) {
			av, _ = strconv.Atoi(trimVer(as[i]))
		}
		if i < len(bs) {
			bv, _ = strconv.Atoi(trimVer(bs[i]))
		}
		if av < bv {
			return -1
		}
		if av > bv {
			return 1
		}
	}
	return 0
}

func trimVer(s string) string {
	s = strings.TrimLeft(s, "vV")
	if i := strings.IndexAny(s, "-+"); i >= 0 {
		s = s[:i]
	}
	return s
}
