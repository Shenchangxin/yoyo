package runtime

import (
	"context"
	"sync"
)

// 同一环回地址同时只跑一路补全。排队不做抢占：先到的请求先做完。
var (
	loopbackMu    sync.Mutex
	loopbackGates = map[string]chan struct{}{}
)

func acquireLoopback(ctx context.Context, base string) (func(), error) {
	loopbackMu.Lock()
	gate := loopbackGates[base]
	if gate == nil {
		gate = make(chan struct{}, 1)
		loopbackGates[base] = gate
	}
	loopbackMu.Unlock()
	select {
	case gate <- struct{}{}:
		return func() { <-gate }, nil
	case <-ctx.Done():
		return nil, ctx.Err()
	}
}
