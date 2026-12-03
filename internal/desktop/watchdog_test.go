// 锁住看门狗的判断：同一段卡死只报一次，恢复会报，窗口不可见时不判渲染卡死，查询被挂住算宿主卡死。

package desktop

import (
	"testing"
	"time"
)

// TestUIJudgeRendererStall 锁住窗口可见且心跳超时只报一次，心跳恢复后报恢复并带上持续时间。
func TestUIJudgeRendererStall(t *testing.T) {
	var j uiJudge
	base := time.Unix(1000, 0)
	beat := base

	if _, changed := j.step(base.Add(10*time.Second), beat, true, false); changed {
		t.Fatal("10s silence is within stallAfter")
	}
	v, changed := j.step(base.Add(20*time.Second), beat, true, false)
	if !changed || v.Kind != stallRenderer || v.Recovered {
		t.Fatalf("want renderer stall, got %+v changed=%v", v, changed)
	}
	if _, changed := j.step(base.Add(25*time.Second), beat, true, false); changed {
		t.Fatal("same stall must be reported once")
	}
	beat = base.Add(28 * time.Second)
	v, changed = j.step(base.Add(30*time.Second), beat, true, false)
	if !changed || !v.Recovered || v.Kind != stallRenderer || v.Lasted != 10*time.Second {
		t.Fatalf("want recovery after 10s, got %+v changed=%v", v, changed)
	}
}

// TestUIJudgeHiddenWindowNeverStalls 锁住窗口不可见时前端不发心跳，不能被判成卡死。
func TestUIJudgeHiddenWindowNeverStalls(t *testing.T) {
	var j uiJudge
	base := time.Unix(1000, 0)
	if _, changed := j.step(base.Add(10*time.Minute), base, false, false); changed {
		t.Fatal("hidden window must not stall")
	}
}

// TestUIJudgeHostStall 锁住窗口查询被挂住算宿主卡死，且优先于渲染卡死；查询返回后报恢复。
func TestUIJudgeHostStall(t *testing.T) {
	var j uiJudge
	base := time.Unix(1000, 0)
	v, changed := j.step(base, base, true, true)
	if !changed || v.Kind != stallHost {
		t.Fatalf("want host stall, got %+v changed=%v", v, changed)
	}
	v, changed = j.step(base.Add(5*time.Second), base.Add(4*time.Second), true, false)
	if !changed || !v.Recovered || v.Kind != stallHost {
		t.Fatalf("want host recovery, got %+v changed=%v", v, changed)
	}
}
