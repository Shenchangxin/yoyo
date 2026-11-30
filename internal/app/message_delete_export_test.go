package app

import "github.com/Shenchangxin/yoyo/internal/reach"

// UpdateReachLogForTest 让外部测试包改资讯账本。只在测试里编译。
func (a *App) UpdateReachLogForTest(fn func(*reach.Log)) { a.updateReachLog(fn) }

// ReachLogForTest 让外部测试包读资讯账本。只在测试里编译。
func (a *App) ReachLogForTest() reach.Log { return a.readReachLog() }
