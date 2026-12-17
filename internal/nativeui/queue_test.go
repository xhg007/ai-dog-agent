package nativeui

import "testing"

func TestQueueDelete(t *testing.T) {
	q := []queuedMsg{{text: "a"}, {text: "b"}, {text: "c"}}
	got := queueDelete(q, 1)
	if len(got) != 2 || got[0].text != "a" || got[1].text != "c" {
		t.Fatalf("queueDelete(1) = %+v, want a,c", got)
	}
	if out := queueDelete(q, -1); len(out) != 3 {
		t.Fatalf("越界删除应原样返回，得到 %+v", out)
	}
	if out := queueDelete(q, 3); len(out) != 3 {
		t.Fatalf("越界删除应原样返回，得到 %+v", out)
	}
}

func TestQueueMoveFront(t *testing.T) {
	q := []queuedMsg{{text: "a"}, {text: "b"}, {text: "c"}}
	got := queueMoveFront(q, 2)
	if len(got) != 3 || got[0].text != "c" || got[1].text != "a" || got[2].text != "b" {
		t.Fatalf("queueMoveFront(2) = %+v, want c,a,b", got)
	}
	if out := queueMoveFront(q, 0); len(out) != 3 || out[0].text != "a" {
		t.Fatalf("移到队首应原样返回，得到 %+v", out)
	}
	if out := queueMoveFront(q, 3); len(out) != 3 || out[0].text != "a" {
		t.Fatalf("越界移到队首应原样返回，得到 %+v", out)
	}
	// 输入切片不应被原地修改
	if q[0].text != "a" || q[2].text != "c" {
		t.Fatalf("原队列被修改: %+v", q)
	}
}
