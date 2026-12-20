// images.go 从工单正文里的 @file: 路径取出图片，挂到 UserMessage.Parts。
// 工人只在 agent 声明了 image 能力时才把这些片段发给 ACP。没有能力时路径仍留在正文里。

package superagent

import (
	"os"
	"path/filepath"
	"strings"

	"github.com/Shenchangxin/yoyo/internal/agentloop"
)

const maxTicketImage = 8 << 20

// withImages 把 text 里能读到的图片路径挂到消息上。读不到的路径原样留在正文。
func withImages(msg agentloop.UserMessage) agentloop.UserMessage {
	msg.Parts = append(msg.Parts, imageParts(msg.Text)...)
	return msg
}

func imageParts(text string) []agentloop.Part {
	var out []agentloop.Part
	seen := map[string]bool{}
	for _, field := range strings.Fields(text) {
		path := strings.TrimPrefix(field, "@file:")
		if path == field || path == "" || seen[path] {
			continue
		}
		if !imageExt(path) {
			continue
		}
		seen[path] = true
		info, err := os.Stat(path)
		if err != nil || info.IsDir() || info.Size() <= 0 || info.Size() > maxTicketImage {
			continue
		}
		out = append(out, agentloop.Part{Type: "image", URL: path, MIME: imageMIME(path)})
	}
	return out
}

func imageExt(path string) bool {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".png", ".jpg", ".jpeg", ".gif", ".webp":
		return true
	}
	return false
}

func imageMIME(path string) string {
	switch strings.ToLower(filepath.Ext(path)) {
	case ".jpg", ".jpeg":
		return "image/jpeg"
	case ".gif":
		return "image/gif"
	case ".webp":
		return "image/webp"
	default:
		return "image/png"
	}
}
