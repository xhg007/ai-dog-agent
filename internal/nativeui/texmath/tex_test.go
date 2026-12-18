package texmath

import (
	"fmt"
	"testing"
)

func TestFormulaCacheLimit(t *testing.T) {
	c := newFormulaCacheStore(3)
	for i := 0; i < 5; i++ {
		c.put(formulaKey{src: fmt.Sprintf("x^{%d}", i)}, &formula{})
	}
	c.mu.Lock()
	n := len(c.items)
	c.mu.Unlock()
	if n != 3 {
		t.Fatalf("缓存条数 = %d，期望 3", n)
	}
	if c.get(formulaKey{src: "x^{0}"}) != nil || c.get(formulaKey{src: "x^{1}"}) != nil {
		t.Fatal("最旧的缓存项应被淘汰")
	}
	if c.get(formulaKey{src: "x^{2}"}) == nil || c.get(formulaKey{src: "x^{4}"}) == nil {
		t.Fatal("较新的缓存项应保留")
	}
	// 命中会刷新 LRU 顺序：x^2 成为最近使用后，再插入应淘汰 x^3 而不是 x^2。
	_ = c.get(formulaKey{src: "x^{2}"})
	c.put(formulaKey{src: "x^{5}"}, &formula{})
	if c.get(formulaKey{src: "x^{3}"}) != nil {
		t.Fatal("x^3 应被淘汰")
	}
	if c.get(formulaKey{src: "x^{2}"}) == nil {
		t.Fatal("刚被访问过的 x^2 不应被淘汰")
	}
}
