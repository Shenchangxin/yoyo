// wait.go 在进程退出时先收下已经到达的回合结果，避免把成功收尾误报成 exited。

package nativeworker

// takeExit 在进程退出后先非阻塞取已经到达的回合结果。没有结果时返回 exited。
func takeExit(done <-chan error, exited error) error {
	select {
	case err := <-done:
		return err
	default:
		return exited
	}
}

// takeClaudeExit 和 takeExit 一样，给 Claude 的 result 通道用。
func takeClaudeExit(done <-chan claudeResult, exited error) error {
	select {
	case r := <-done:
		return r.err
	default:
		return exited
	}
}

// takeReply 在进程退出后先收下已经到达的 RPC 答复。
func takeReply(ch <-chan rpcReply, exited error) (rpcReply, error) {
	select {
	case r := <-ch:
		return r, nil
	default:
		return rpcReply{}, exited
	}
}
