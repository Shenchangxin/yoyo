package desktop

import "testing"

func TestItemPumpFlushesOneBatch(t *testing.T) {
	var got [][]any
	p := &itemPump{emit: func(items []any) {
		got = append(got, append([]any(nil), items...))
	}}
	p.add("a")
	p.add("b")
	p.flush()
	if len(got) != 1 || len(got[0]) != 2 || got[0][0] != "a" || got[0][1] != "b" {
		t.Fatalf("got %#v", got)
	}
	p.flush()
	if len(got) != 1 {
		t.Fatalf("empty flush emitted %#v", got)
	}
}

func TestItemPumpBurstsAtCap(t *testing.T) {
	var n int
	p := &itemPump{emit: func(items []any) { n += len(items) }}
	for i := 0; i < itemBurst; i++ {
		p.add(i)
	}
	p.flush()
	if n != itemBurst {
		t.Fatalf("burst emitted %d", n)
	}
}
