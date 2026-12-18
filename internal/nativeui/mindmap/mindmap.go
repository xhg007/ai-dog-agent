// Package mindmap 把缩进大纲渲染为思维导图（移植自 mygo-native-ui 的 ui/mindmap）：
// 中心主题在中间，分支向左右两侧展开、各自按分支着色，子项按树形远离主题排列；
// 带子项的节点末端有折叠圆点，折叠时显示子项数量；点击节点可选中（Chosen 返回）。
//
// 导图与内容同大；请放入可双向滚动的容器中。
//
// mindmap.View(&st, "中心主题", items)
//
// 本包移植自 github.com/xingkaixin/mygo-native-ui 的 ui/mindmap（MIT License, Copyright (c) 2026 XingKaiXin），
// 按本项目 mygo 版本 API 与主题色适配。
package mindmap

import (
	"fmt"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
)

// Item 是导图的一项：文本与层级（0 为直接挂在中心主题下的分支，
// 子项在其父项基础上加 1）。
type Item struct {
	Text  string
	Depth int
}

// State 保存一张导图的状态：折叠的项与当前选中的项（按索引），每张导图一份。
type State struct {
	closed map[int]bool
	// chosen 是选中项的索引加 1，使零值 State 表示未选中任何项。
	chosen int
	// rev 在折叠或选中变化时递增，触发视图重建（mygo v1 的响应式信号）。
	rev *ui.Signal[int]
}

// Chosen 返回选中项的索引。
func (s *State) Chosen() (int, bool) { return s.chosen - 1, s.chosen > 0 }

// bump 递增版本号，通知依赖的视图重建。
func (s *State) bump() {
	if s.rev != nil {
		s.rev.Update(func(v int) int { return v + 1 })
	}
}

type node struct {
	kids []int
	// w 与 h 是项的尺寸，tall 是其下整棵树的高度。
	w, h, tall float32
	x, y       float32
	left       bool
	branch     int
	shown      bool
}

// View 创建中心主题为 title、分支为 items 的思维导图。
func View(s *State, title string, items []Item) ui.Element {
	if s.closed == nil {
		s.closed = map[int]bool{}
	}
	if s.rev == nil {
		s.rev = ui.NewSignal(0)
	}
	outer := ui.Box()
	outer.Children(func() {
		ui.Dynamic(func() {
			_ = s.rev.Get()
			draw(s, title, items)
		})
	})
	return outer
}

// draw 构建当前状态下的导图元素。
func draw(st *State, title string, items []Item) {
	c := ui.Current()
	if c == nil {
		return
	}
	t := c.Theme()
	if t == nil {
		return
	}
	gapX, gapY, pad := t.Space(10), t.Space(2), t.Space(8)
	padX, padY := t.Space(3), t.Space(1.5)
	// 中心主题是最后的节点 n，位于各项之后。
	n := len(items)
	nodes := make([]node, n+1)
	var stack []int
	for i, it := range items {
		for len(stack) > 0 && items[stack[len(stack)-1]].Depth >= it.Depth {
			stack = stack[:len(stack)-1]
		}
		parent := n
		if len(stack) > 0 {
			parent = stack[len(stack)-1]
		}
		nodes[parent].kids = append(nodes[parent].kids, i)
		stack = append(stack, i)
	}
	size := func(i int) (float32, s.Weight) {
		if i == n {
			return t.FontSize + 6, s.Bold
		}
		if items[i].Depth == 0 {
			return t.FontSize + 1, s.Semibold
		}
		return t.FontSize, s.Regular
	}
	for i := range nodes {
		text := title
		if i < n {
			text = items[i].Text
		}
		fs, wt := size(i)
		layout := c.ShapeText(text, s.Of(s.FontSize(fs), s.FontWeight(wt)), 0)
		w, h := layout.Width, layout.Height
		px, py := padX, padY
		if i == n {
			px, py = t.Space(5), t.Space(3)
		}
		nodes[i].w, nodes[i].h = max(w, t.Space(4))+2*px, h+2*py
	}
	var measure func(i int) float32
	measure = func(i int) float32 {
		nd := &nodes[i]
		nd.tall = nd.h
		if i < n && st.closed[i] {
			return nd.tall
		}
		var sum float32
		for k, j := range nd.kids {
			if k > 0 {
				sum += gapY
			}
			sum += measure(j)
		}
		nd.tall = max(nd.h, sum)
		return nd.tall
	}
	root := &nodes[n]
	var right, left []int
	// 两侧按项划分（不管是否折叠），这样折叠一个分支不会移动其它项。
	var leaves func(i int) int
	leaves = func(i int) int {
		k := 0
		for _, j := range nodes[i].kids {
			k += leaves(j)
		}
		return max(1, k)
	}
	total, acc := leaves(n), 0
	for k, j := range root.kids {
		measure(j)
		nodes[j].branch = k
		w := leaves(j)
		if len(left) == 0 && (k == 0 || 2*acc+w <= total) {
			right = append(right, j)
			acc += w
		} else {
			left = append(left, j)
		}
	}
	// place 放置节点 i：中点位于 y，朝向主题的一侧位于 x，其子树在其外侧。
	var place func(i int, x, y float32, left bool, branch int)
	place = func(i int, x, y float32, left bool, branch int) {
		nd := &nodes[i]
		nd.left, nd.branch, nd.shown = left, branch, true
		nd.y = y - nd.h/2
		nd.x = x
		if left {
			nd.x = x - nd.w
		}
		if st.closed[i] {
			return
		}
		next := x + nd.w + gapX
		if left {
			next = x - nd.w - gapX
		}
		stackKids(nodes, nd.kids, next, y, gapY, left, branch, place)
	}
	root.shown = true
	root.x, root.y = -root.w/2, -root.h/2
	stackKids(nodes, right, root.w/2+gapX, 0, gapY, false, -1, place)
	stackKids(nodes, left, -root.w/2-gapX, 0, gapY, true, -1, place)
	minX, minY, maxX, maxY := root.x, root.y, root.x+root.w, root.y+root.h
	for _, nd := range nodes {
		if nd.shown {
			minX, minY = min(minX, nd.x), min(minY, nd.y)
			maxX, maxY = max(maxX, nd.x+nd.w), max(maxY, nd.y+nd.h)
		}
	}
	ox, oy := pad-minX, pad-minY
	box := ui.Box().Style(s.Width(maxX-minX+2*pad), s.Height(maxY-minY+2*pad))
	var under func(i int) int
	under = func(i int) int {
		k := 0
		for _, j := range nodes[i].kids {
			k += 1 + under(j)
		}
		return k
	}
	box.Draw(func(p *ui.Painter, r ui.Rect) {
		for i, nd := range nodes {
			if nd.shown && i < n && items[i].Depth > 0 {
				x, y := r.X+ox+nd.x, r.Y+oy+nd.y+nd.h
				p.Line(x, y, x+nd.w, y, 1.5, hue(nd.branch))
			}
			if !nd.shown || (i < n && st.closed[i]) {
				continue
			}
			for _, j := range nd.kids {
				kid := nodes[j]
				x0, x1 := nd.x+nd.w, kid.x
				if kid.left {
					x0, x1 = nd.x, kid.x+kid.w
				}
				y0, y1 := nd.y+nd.h/2, kid.y+kid.h/2
				if i < n && items[i].Depth > 0 {
					y0 = nd.y + nd.h
				}
				if items[j].Depth > 0 {
					y1 = kid.y + kid.h
				}
				x0, y0, x1, y1 = r.X+ox+x0, r.Y+oy+y0, r.X+ox+x1, r.Y+oy+y1
				dx := (x1 - x0) / 2
				var path ui.Path
				path.MoveTo(x0, y0).CubeTo(x0+dx, y0, x1-dx, y1, x1, y1)
				width := float32(2.5)
				if i < n {
					width = 1.5
				}
				p.StrokePath(&path, width, hue(kid.branch))
			}
		}
	})
	box.Children(func() {
		for i, nd := range nodes {
			if !nd.shown {
				continue
			}
			text := title
			if i < n {
				text = items[i].Text
			}
			fs, wt := size(i)
			el := ui.ButtonBase().Style(
				s.Position(s.Absolute), s.Left(ox+nd.x), s.Top(oy+nd.y),
				s.Width(nd.w), s.Height(nd.h), s.Justify(s.Center), s.Align(s.Center),
			).Label(text)
			color := t.Text
			switch {
			case i == n:
				el.Style(s.Background(t.Text), s.Radius(nd.h/2))
				color = t.Background
			case items[i].Depth == 0:
				el.Style(s.Background(hue(nd.branch).Alpha(0.16)), s.BorderWidth(1.5), s.BorderColor(hue(nd.branch)), s.Radius(t.Space(2)))
			default:
				el.Style(s.Radius(t.Space(1)), s.Hover(s.Background(t.SurfaceHover)))
			}
			if i < n {
				if st.chosen == i+1 {
					el.Style(s.BorderWidth(2), s.BorderColor(t.Accent))
				}
				idx := i
				el.OnClick(func() {
					st.chosen = idx + 1
					st.bump()
				})
			}
			el.Children(func() {
				ui.Text(text).Style(s.FontSize(fs), s.FontWeight(wt), s.TextColor(color), s.SingleLine(true))
			})
			if i < n && len(nd.kids) > 0 {
				fold(st, i, nd, ox, oy, items[i].Depth == 0, under(i))
			}
		}
	})
}

// stackKids 把 kids 一个接一个竖直放置，整体中点位于 y。
func stackKids(nodes []node, kids []int, x, y, gapY float32, left bool, branch int, place func(int, float32, float32, bool, int)) {
	var total float32
	for k, j := range kids {
		if k > 0 {
			total += gapY
		}
		total += nodes[j].tall
	}
	top := y - total/2
	for _, j := range kids {
		b := branch
		if b < 0 {
			b = nodes[j].branch
		}
		place(j, x, top+nodes[j].tall/2, left, b)
		top += nodes[j].tall + gapY
	}
}

// fold 在项 i 的外端显示折叠圆点；折叠时显示其下项的总数。
func fold(st *State, i int, nd node, ox, oy float32, branch bool, count int) {
	c := ui.Current()
	if c == nil {
		return
	}
	t := c.Theme()
	if t == nil {
		return
	}
	closed := st.closed[i]
	d := t.Space(3.5)
	if closed {
		d = t.Space(5)
	}
	cx := ox + nd.x + nd.w + t.Space(1) + d/2
	if nd.left {
		cx = ox + nd.x - t.Space(1) - d/2
	}
	cy := oy + nd.y + nd.h
	if branch {
		cy = oy + nd.y + nd.h/2
	}
	b := ui.ButtonBase().Style(
		s.Position(s.Absolute), s.Left(cx-d/2), s.Top(cy-d/2),
		s.Width(d), s.Height(d), s.Radius(d/2), s.Justify(s.Center), s.Align(s.Center),
	).Label("Fold")
	idx := i
	b.OnClick(func() {
		st.closed[idx] = !st.closed[idx]
		st.bump()
	})
	color := hue(nd.branch)
	if !closed {
		b.Style(s.Background(t.Background), s.BorderWidth(1.5), s.BorderColor(color))
		return
	}
	b.Label("Unfold").Style(s.Background(color)).Children(func() {
		ui.Text(fmt.Sprint(count)).Style(s.FontSize(t.FontSize-3), s.FontWeight(s.Bold), s.TextColor(s.RGB(255, 255, 255)))
	})
}

// hue 返回分支 k 的颜色：按黄金角绕色轮旋转，使相邻分支颜色不同。
func hue(k int) s.Color {
	return s.Oklch(0.64, 0.15, float32((20+k*137)%360))
}
