package texmath

// 本包移植自 github.com/xingkaixin/mygo-native-ui 的 ui/tex（MIT License, Copyright (c) 2026 XingKaiXin），
// 按本项目 mygo 版本 API 与主题色（style.Palette）适配。

import (
	"sync"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"golang.org/x/image/font/sfnt"
)

// formula is a formula laid out: its box and items, and the edges of its
// ink, which may stick out of the box.
type formula struct {
	box
	x0, y0, x1, y1 float32
}

type formulaKey struct {
	src  string
	size float32
	st   style
}

// formulaCacheLimit 是公式排版缓存的最大条数，避免流式输出的中间公式无限占用内存。
const formulaCacheLimit = 256

// formulaCacheStore 是带条数上限的 LRU 公式缓存。
type formulaCacheStore struct {
	mu    sync.Mutex
	limit int
	items map[formulaKey]*formula
	order []formulaKey
}

func newFormulaCacheStore(limit int) *formulaCacheStore {
	return &formulaCacheStore{limit: limit, items: make(map[formulaKey]*formula)}
}

func (c *formulaCacheStore) get(key formulaKey) *formula {
	c.mu.Lock()
	defer c.mu.Unlock()
	f, ok := c.items[key]
	if !ok {
		return nil
	}
	c.touchLocked(key)
	return f
}

func (c *formulaCacheStore) touchLocked(key formulaKey) {
	for i, k := range c.order {
		if k == key {
			c.order = append(c.order[:i], c.order[i+1:]...)
			break
		}
	}
	c.order = append(c.order, key)
}

func (c *formulaCacheStore) put(key formulaKey, f *formula) {
	if c.limit <= 0 {
		return
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	if _, exists := c.items[key]; exists {
		c.items[key] = f
		c.touchLocked(key)
		return
	}
	for len(c.items) >= c.limit && len(c.order) > 0 {
		old := c.order[0]
		c.order = c.order[1:]
		delete(c.items, old)
	}
	c.items[key] = f
	c.order = append(c.order, key)
}

var formulaCache = newFormulaCacheStore(formulaCacheLimit)

// typeset lays out src at size in the given TeX style (display for block
// math, textStyle for inline math). Results are cached per source/size/style.
func typeset(src string, size float32, st style) *formula {
	key := formulaKey{src: src, size: size, st: st}
	if f := formulaCache.get(key); f != nil {
		return f
	}
	atoms, _ := parse(src)
	l := &layout{m: mathFace(), size: size}
	f := &formula{box: l.list(atoms, st)}
	f.x0, f.y0, f.x1, f.y1 = 0, -f.h, f.w, f.d
	for _, it := range f.items {
		x0, y0, x1, y1 := it.x, it.y, it.x+it.w, it.y+it.h
		switch {
		case it.g != nil:
			x0, y0, x1, y1 = it.x+it.g.x0*it.em, it.y+it.g.y0*it.em, it.x+it.g.x1*it.em, it.y+it.g.y1*it.em
		case len(it.sys) > 0:
			last := it.sys[len(it.sys)-1]
			x1, y0, y1 = it.x+last.X+last.Advance, it.y-it.em, it.y+0.3*it.em
		}
		f.x0, f.y0, f.x1, f.y1 = min(f.x0, x0), min(f.y0, y0), max(f.x1, x1), max(f.y1, y1)
	}
	formulaCache.put(key, f)
	return f
}

// View typesets src, TeX math, in display style at size DIPs (a fifth
// larger than body text is typical) and in the palette's colors. The
// returned element is as wide and high as the formula's ink.
func View(src string, size float32) ui.Element {
	f := typeset(src, size, display)
	w, h := f.x1-f.x0, f.y1-f.y0
	return ui.Box().Style(s.Width(w), s.Height(h)).Label(src).Draw(func(p *ui.Painter, r ui.Rect) {
		f.paint(p, r.X-f.x0, r.Y-f.y0)
	})
}

// Inline returns the metrics and painter of src set as inline (text style)
// math at size: its width, the height above its baseline and the depth
// below it. ok is false when src produced nothing.
func Inline(src string, size float32) (width, height, depth float32, draw func(p *ui.Painter, r ui.Rect), ok bool) {
	f := typeset(src, size, textStyle)
	if f == nil || len(f.items) == 0 {
		return 0, 0, 0, nil, false
	}
	return f.x1 - f.x0, -f.y0, f.y1, func(p *ui.Painter, r ui.Rect) {
		f.paint(p, r.X-f.x0, r.Y-f.y0)
	}, true
}

// paint draws f with its origin at x, y.
func (f *formula) paint(p *ui.Painter, x, y float32) {
	var path ui.Path
	for _, it := range f.items {
		c := it.ink.color()
		switch {
		case it.sys != nil:
			p.Glyphs(it.sys, x+it.x, y+it.y, c)
			continue
		case it.g != nil:
			it.g.path(&path, x+it.x, y+it.y, it.em)
		default:
			x0, y0 := x+it.x, y+it.y
			path.Reset().MoveTo(x0, y0).LineTo(x0+it.w, y0).LineTo(x0+it.w, y0+it.h).LineTo(x0, y0+it.h).Close()
		}
		p.FillPath(&path, c)
	}
}

// path sets p to o's outline with its origin at x, y, em DIPs to the em.
func (o *outline) path(p *ui.Path, x, y, em float32) {
	p.Reset()
	pts := o.pts
	pt := func() (float32, float32) {
		q := pts[0]
		pts = pts[1:]
		return x + q[0]*em, y + q[1]*em
	}
	for i, op := range o.ops {
		switch op {
		case sfnt.SegmentOpMoveTo:
			if i > 0 {
				p.Close()
			}
			p.MoveTo(pt())
		case sfnt.SegmentOpLineTo:
			p.LineTo(pt())
		case sfnt.SegmentOpQuadTo:
			cx, cy := pt()
			x1, y1 := pt()
			p.QuadTo(cx, cy, x1, y1)
		case sfnt.SegmentOpCubeTo:
			c1x, c1y := pt()
			c2x, c2y := pt()
			x1, y1 := pt()
			p.CubeTo(c1x, c1y, c2x, c2y, x1, y1)
		}
	}
	if len(o.ops) > 0 {
		p.Close()
	}
}
