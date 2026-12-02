package app

// 拥有：把模型的文本增量接到工人的实时正文上。
// 不拥有：增量放在哪、怎么展示，那些在 superagent 的草稿板和任务页。

import "github.com/Shenchangxin/yoyo/internal/runtime"

// textStream 返回给 desk.Bridge.OpenStream 用的开流函数：只把可见正文的增量交给 onDelta，推理、工具参数和用量都不管。
// 不打流帧，也不给这次调用起尝试编号，工人的会话里没有人按它去收帧。
func textStream(onDelta func(string)) func(turn, step int) (string, func(runtime.StreamChunk), func(string)) {
	return func(int, int) (string, func(runtime.StreamChunk), func(string)) {
		emit := func(ch runtime.StreamChunk) {
			if ch.Type == runtime.ChunkTextDelta && ch.Text != "" {
				onDelta(ch.Text)
			}
		}
		return "", emit, nil
	}
}
