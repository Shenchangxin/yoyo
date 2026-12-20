// rpc.go 拥有原生工人的换行 JSON：读写一行、JSON-RPC 2.0（Codex），以及不带 jsonrpc 字段的 ZCode 帧。
// 一行上限 32 MiB。不拥有各协议的方法和事件含义。

package nativeworker

import (
	"bufio"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"sync"
)

const maxLine = 32 << 20

var errLineTooLong = errors.New("native frame exceeds 32 MiB")

// lineRW 在一对读写端上按行收发 JSON。
type lineRW struct {
	r  *bufio.Reader
	w  io.Writer
	mu sync.Mutex
}

func newLineRW(r io.Reader, w io.Writer) *lineRW {
	return &lineRW{r: bufio.NewReaderSize(r, 64*1024), w: w}
}

func (l *lineRW) write(v any) error {
	data, err := json.Marshal(v)
	if err != nil {
		return err
	}
	data = append(data, '\n')
	l.mu.Lock()
	defer l.mu.Unlock()
	_, err = l.w.Write(data)
	return err
}

func (l *lineRW) read() (json.RawMessage, error) {
	var buf []byte
	for {
		part, err := l.r.ReadSlice('\n')
		if len(buf)+len(part) > maxLine {
			return nil, errLineTooLong
		}
		buf = append(buf, part...)
		if err == nil {
			break
		}
		if errors.Is(err, bufio.ErrBufferFull) {
			continue
		}
		if len(buf) == 0 {
			return nil, err
		}
		break
	}
	for len(buf) > 0 && (buf[len(buf)-1] == '\n' || buf[len(buf)-1] == '\r') {
		buf = buf[:len(buf)-1]
	}
	if len(buf) == 0 {
		return l.read()
	}
	if !json.Valid(buf) {
		return nil, fmt.Errorf("native protocol: not json")
	}
	return json.RawMessage(append([]byte(nil), buf...)), nil
}

// rpcMsg 是一帧 JSON-RPC 2.0。
type rpcMsg struct {
	JSONRPC string          `json:"jsonrpc,omitempty"`
	ID      json.RawMessage `json:"id,omitempty"`
	Method  string          `json:"method,omitempty"`
	Params  json.RawMessage `json:"params,omitempty"`
	Result  json.RawMessage `json:"result,omitempty"`
	Error   *rpcError       `json:"error,omitempty"`
}

type rpcError struct {
	Code    int             `json:"code"`
	Message string          `json:"message"`
	Data    json.RawMessage `json:"data,omitempty"`
}

func (e *rpcError) Error() string {
	if e == nil {
		return ""
	}
	return e.Message
}

func rpcID(n int) json.RawMessage {
	b, _ := json.Marshal(n)
	return b
}

func parseID(raw json.RawMessage) int {
	var n int
	if json.Unmarshal(raw, &n) == nil {
		return n
	}
	var s string
	if json.Unmarshal(raw, &s) == nil {
		fmt.Sscanf(s, "%d", &n)
	}
	return n
}
