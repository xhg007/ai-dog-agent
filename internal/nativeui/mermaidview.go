package nativeui

import (
	"fmt"
	"math"
	"regexp"
	"strconv"
	"strings"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"

	"ai-dog-agent/internal/nativeui/mindmap"
)

// mermaidBlockView 把 ```mermaid 代码块按其首行关键字分派到对应的图表渲染器：
// 目前支持 mindmap（思维导图）、pie（饼图）、erDiagram（ER 图）；未知类型保留为
// 默认代码块显示。
func mermaidBlockView(b *markdown.CodeBlockView) {
	var mm mindmap.State
	ui.Dynamic(func() {
		if b.Open() {
			markdown.DefaultCodeBlock(b)
			return
		}
		src := b.Code()
		switch mermaidKind(src) {
		case "mindmap":
			title, items := parseMindmapOutline(src)
			if title == "" {
				markdown.DefaultCodeBlock(b)
				return
			}
			diagramCard(func() {
				mindmap.View(&mm, title, items)
			})
		case "pie":
			spec, ok := parseMermaidPie(src)
			if !ok {
				markdown.DefaultCodeBlock(b)
				return
			}
			diagramCard(func() {
				pieDiagram(spec)
			})
		case "erDiagram":
			spec, ok := parseMermaidER(src)
			if !ok {
				markdown.DefaultCodeBlock(b)
				return
			}
			diagramCard(func() {
				erDiagram(spec)
			})
		default:
			markdown.DefaultCodeBlock(b)
		}
	})
}

// diagramCard 是 Mermaid 图表的卡片容器：带浅色表面背景与边框，可双向滚动，
// 限制最大高度，避免长图撑破消息区域。
func diagramCard(children func()) {
	ui.Box().Style(
		s.Width(s.Fill), s.MaxHeight(480), s.Overflow(s.ScrollBoth),
		s.Padding(10), s.Radius(10),
		s.Background(s.Palette.Surface), s.BorderWidth(1), s.BorderColor(s.Palette.Border),
	).Children(children)
}

// mermaidKind 返回 Mermaid 源码首个非空、非注释行的第一个词（图表类型）。
func mermaidKind(src string) string {
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		return strings.Fields(line)[0]
	}
	return ""
}

// ---------------- pie ----------------

// mermaidPie 是一张 Mermaid 饼图：标题、是否展示数值与各扇区。
type mermaidPie struct {
	Title    string
	ShowData bool
	Slices   []mermaidPieSlice
}

// mermaidPieSlice 是饼图的一个扇区：标签与数值。
type mermaidPieSlice struct {
	Label string
	Value float64
}

// parseMermaidPie 解析 Mermaid pie 源码：
//
//	pie title 代码行数分布
//		"internal/agent" : 45
//		"internal/agentspec" : 15
func parseMermaidPie(src string) (mermaidPie, bool) {
	var spec mermaidPie
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		if line == "" || strings.HasPrefix(line, "%%") {
			continue
		}
		lower := strings.ToLower(line)
		switch {
		case strings.HasPrefix(lower, "pie") && (len(lower) == 3 || lower[3] == ' ' || lower[3] == '\t'):
			spec.ShowData, spec.Title = parsePieHeader(line[3:])
		case strings.HasPrefix(lower, "title ") || lower == "title":
			spec.Title = strings.TrimSpace(line[len("title"):])
		default:
			i := strings.LastIndex(line, ":")
			if i < 0 {
				continue
			}
			label := strings.TrimSpace(line[:i])
			label = strings.Trim(label, `"`)
			v, err := strconv.ParseFloat(strings.TrimSpace(line[i+1:]), 64)
			if err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			spec.Slices = append(spec.Slices, mermaidPieSlice{Label: label, Value: v})
		}
	}
	if len(spec.Slices) == 0 {
		return spec, false
	}
	total := 0.0
	for _, sl := range spec.Slices {
		total += sl.Value
	}
	return spec, total > 0
}

// parsePieHeader 解析 `pie` 之后的部分：showData 与 title。
func parsePieHeader(rest string) (show bool, title string) {
	rest = strings.TrimSpace(rest)
	for rest != "" {
		lower := strings.ToLower(rest)
		switch {
		case strings.HasPrefix(lower, "showdata"):
			show = true
			rest = strings.TrimSpace(rest[len("showdata"):])
		case strings.HasPrefix(lower, "title"):
			title = strings.TrimSpace(rest[len("title"):])
			if strings.HasSuffix(strings.ToLower(title), " showdata") {
				title = strings.TrimSpace(title[:len(title)-len(" showdata")])
				show = true
			}
			return show, title
		default:
			i := strings.IndexAny(rest, " \t")
			if i < 0 {
				return show, title
			}
			rest = strings.TrimSpace(rest[i:])
		}
	}
	return show, title
}

// pieColor 返回第 i 个扇区的颜色：沿色轮按固定步长取色，保证相邻扇区可分辨。
func pieColor(i int) s.Color {
	return s.Oklch(0.66, 0.15, float32((210+i*53)%360))
}

// pieDiagram 渲染饼图：左侧扇形、右侧图例与百分比。
func pieDiagram(spec mermaidPie) {
	total := 0.0
	for _, sl := range spec.Slices {
		total += sl.Value
	}
	ui.Column().Style(s.Gap(8)).Children(func() {
		if spec.Title != "" {
			ui.Text(spec.Title).Style(s.FontSize(14), s.FontWeight(s.Bold), s.TextColor(s.Palette.Text))
		}
		ui.Row().Style(s.Direction(s.Horizontal), s.Gap(16), s.Align(s.Center)).Children(func() {
			ui.Box().Style(s.Width(180), s.Height(180)).Draw(func(p *ui.Painter, r ui.Rect) {
				th := p.Theme()
				cx, cy := r.X+r.W/2, r.Y+r.H/2
				rad := min(r.W, r.H)/2 - 3
				start := float32(-math.Pi / 2)
				for i, sl := range spec.Slices {
					frac := sl.Value / total
					sweep := float32(frac * 2 * math.Pi)
					color := pieColor(i)
					if frac >= 0.9999 {
						var full ui.Path
						full.Circle(cx, cy, rad)
						p.FillPath(&full, color)
						continue
					}
					if sweep <= 0 {
						continue
					}
					var path ui.Path
					path.MoveTo(cx, cy)
					const steps = 64
					for k := 0; k <= steps; k++ {
						a := start + sweep*float32(k)/steps
						path.LineTo(cx+rad*float32(math.Cos(float64(a))), cy+rad*float32(math.Sin(float64(a))))
					}
					path.Close()
					p.FillPath(&path, color)
					p.StrokePath(&path, 1, th.Background)
					start += sweep
				}
			})
			ui.Column().Style(s.Gap(5)).Children(func() {
				for i, sl := range spec.Slices {
					pct := sl.Value / total * 100
					label := fmt.Sprintf("%s  %.1f%%", sl.Label, pct)
					if spec.ShowData {
						label = fmt.Sprintf("%s  %s (%.1f%%)", sl.Label, formatPieValue(sl.Value), pct)
					}
					ui.Row().Style(s.Direction(s.Horizontal), s.Gap(6), s.Align(s.Center)).Children(func() {
						ui.Box().Style(s.Width(10), s.Height(10), s.Radius(2), s.Background(pieColor(i)))
						ui.Text(label).Style(s.FontSize(12), s.TextColor(s.Palette.Text))
					})
				}
			})
		})
	})
}

// formatPieValue 格式化饼图数值：整数不带小数点，小数保留原精度。
func formatPieValue(v float64) string {
	if v == math.Trunc(v) {
		return strconv.FormatInt(int64(v), 10)
	}
	return strconv.FormatFloat(v, 'f', -1, 64)
}

// ---------------- erDiagram ----------------

// erField 是 ER 图实体的一个属性：字段名、类型与键标记（PK / FK / UK）。
type erField struct {
	Name string
	Type string
	Key  string
}

// erEntity 是 ER 图的一个实体：名称与属性列表。
type erEntity struct {
	Name   string
	Fields []erField
}

// erRelation 是实体间的一条关系：两端实体、两端基数标记与关系名。
type erRelation struct {
	Left, Right         string
	LeftMark, RightMark string
	Label               string
	Dotted              bool
}

// mermaidER 是一张 Mermaid ER 图。
type mermaidER struct {
	Entities  []erEntity
	Relations []erRelation
}

var erRelPattern = regexp.MustCompile(`^(\S+)\s+([|o{}]{2})(--|\.\.)([|o{}]{2})\s+(\S+)\s*(?::\s*(.*))?$`)

// parseMermaidER 解析 Mermaid erDiagram 源码：实体块（属性、PK/FK 标记）与关系行。
func parseMermaidER(src string) (mermaidER, bool) {
	var spec mermaidER
	index := map[string]int{}
	entityIdx := func(name string) int {
		name = strings.TrimSpace(name)
		if i, ok := index[name]; ok {
			return i
		}
		i := len(spec.Entities)
		spec.Entities = append(spec.Entities, erEntity{Name: name})
		index[name] = i
		return i
	}
	var current = -1
	for _, raw := range strings.Split(src, "\n") {
		line := strings.TrimSpace(strings.TrimRight(raw, "\r"))
		line = strings.TrimSuffix(line, ";")
		if line == "" || strings.HasPrefix(line, "%%") || strings.EqualFold(line, "erDiagram") {
			continue
		}
		if current >= 0 {
			if line == "}" {
				current = -1
				continue
			}
			if f, ok := parseERField(line); ok {
				spec.Entities[current].Fields = append(spec.Entities[current].Fields, f)
			}
			continue
		}
		if strings.HasSuffix(line, "{") {
			name := strings.TrimSpace(strings.TrimSuffix(line, "{"))
			name = erEntityDisplay(name)
			current = entityIdx(name)
			continue
		}
		if m := erRelPattern.FindStringSubmatch(line); m != nil {
			left := erEntityDisplay(m[1])
			right := erEntityDisplay(m[5])
			entityIdx(left)
			entityIdx(right)
			spec.Relations = append(spec.Relations, erRelation{
				Left: left, Right: right,
				LeftMark: m[2], RightMark: m[4],
				Dotted: m[3] == "..",
				Label:  strings.Trim(strings.TrimSpace(m[6]), `"`),
			})
		}
	}
	return spec, len(spec.Entities) > 0
}

// erEntityDisplay 去掉实体名可能带有的别名括号（如 p[Person]）与外层引号。
func erEntityDisplay(raw string) string {
	raw = strings.TrimSpace(strings.Trim(raw, `"`))
	if i := strings.IndexByte(raw, '['); i >= 0 && strings.HasSuffix(raw, "]") {
		if inner := strings.TrimSpace(strings.Trim(raw[i+1:len(raw)-1], `"`)); inner != "" {
			return inner
		}
	}
	return raw
}

// parseERField 解析实体属性行：`type name PK "comment"`。
func parseERField(line string) (erField, bool) {
	if i := strings.IndexByte(line, '"'); i >= 0 {
		line = strings.TrimSpace(line[:i])
	}
	tokens := strings.Fields(line)
	if len(tokens) == 0 {
		return erField{}, false
	}
	if len(tokens) == 1 {
		return erField{Name: tokens[0]}, true
	}
	f := erField{Type: tokens[0], Name: tokens[1]}
	if len(tokens) > 2 {
		f.Key = strings.Join(tokens[2:], " ")
	}
	return f, true
}

// erBox 是布局后实体卡片的位置与尺寸。
type erBox struct {
	X, Y, W, H float32
}

// erDiagram 渲染 ER 图：实体卡片排成两列网格，关系用曲线连接并标出基数与关系名。
func erDiagram(spec mermaidER) {
	fs := float32(14)
	if c := ui.Current(); c != nil {
		if t := c.Theme(); t != nil && t.FontSize > 0 {
			fs = t.FontSize
		}
	}
	fieldSize := fs - 2
	nameSize := fs
	labelSize := fs - 2
	if fieldSize < 10 {
		fieldSize = 10
	}
	measure := func(text string, size float32, wt s.Weight) (float32, float32) {
		l := ui.ShapeText(text, s.Of(s.FontSize(size), s.FontWeight(wt)), 0)
		if l == nil {
			return 0, 0
		}
		return l.Width, l.Height
	}
	pad := float32(10)
	headH := nameSize + 16
	rowH := fieldSize*2 + 4
	// 每个实体的尺寸
	boxes := make([]erBox, len(spec.Entities))
	for i, e := range spec.Entities {
		nameW, _ := measure(e.Name, nameSize, s.Bold)
		lineW := nameW
		for _, f := range e.Fields {
			w, _ := measure(erFieldLine(f), fieldSize, s.Regular)
			lineW = max(lineW, w)
		}
		boxes[i].W = max(lineW+2*pad, 90)
		boxes[i].H = headH + float32(len(e.Fields))*rowH + 6
		if len(e.Fields) == 0 {
			boxes[i].H = headH + 2
		}
	}
	// 两列网格布局
	cols := 2
	if len(spec.Entities) == 1 {
		cols = 1
	}
	nRows := (len(spec.Entities) + cols - 1) / cols
	colW := make([]float32, cols)
	rowHMax := make([]float32, nRows)
	for i, bx := range boxes {
		col := i % cols
		row := i / cols
		colW[col] = max(colW[col], bx.W)
		rowHMax[row] = max(rowHMax[row], bx.H)
	}
	gapX, gapY, margin := float32(56), float32(40), float32(8)
	colX := make([]float32, cols)
	x := margin
	for c := 0; c < cols; c++ {
		colX[c] = x
		x += colW[c] + gapX
	}
	rowY := make([]float32, nRows)
	y := margin
	for r := 0; r < nRows; r++ {
		rowY[r] = y
		y += rowHMax[r] + gapY
	}
	totalW := x - gapX + margin
	totalH := y - gapY + margin
	for i := range boxes {
		col := i % cols
		row := i / cols
		boxes[i].X = colX[col] + (colW[col]-boxes[i].W)/2
		boxes[i].Y = rowY[row]
	}
	findBox := func(name string) (erBox, bool) {
		for i, e := range spec.Entities {
			if e.Name == name {
				return boxes[i], true
			}
		}
		return erBox{}, false
	}
	ui.Box().Style(s.Width(totalW), s.Height(totalH)).Draw(func(p *ui.Painter, r ui.Rect) {
		t := p.Theme()
		// 先画关系线与标签（卡片会盖住线伸入的部分）
		for _, rel := range spec.Relations {
			a, okA := findBox(rel.Left)
			b, okB := findBox(rel.Right)
			if !okA || !okB {
				continue
			}
			drawERRelation(p, t, rel, a, b, r.X, r.Y, labelSize, measure)
		}
		// 再画实体卡片
		for i, e := range spec.Entities {
			bx := boxes[i]
			box := ui.Rect{X: r.X + bx.X, Y: r.Y + bx.Y, W: bx.W, H: bx.H}
			p.Fill(box, t.Background, 8)
			p.Border(box, t.Border, 1, 8)
			p.Line(box.X, box.Y+headH, box.X+box.W, box.Y+headH, 1, t.Border)
			nameW, nameH := measure(e.Name, nameSize, s.Bold)
			_ = nameW
			p.RichText(box.X+pad, box.Y+(headH-nameH)/2, 0,
				ui.Span{Text: e.Name, Style: s.Of(s.FontSize(nameSize), s.FontWeight(s.Bold), s.TextColor(t.Text))})
			if len(e.Fields) == 0 {
				continue
			}
			for k, f := range e.Fields {
				fy := box.Y + headH + float32(k)*rowH
				lineH := rowH
				_, lh := measure(erFieldLine(f), fieldSize, s.Regular)
				spans := []ui.Span{
					{Text: f.Name, Style: s.Of(s.FontSize(fieldSize), s.FontWeight(s.Semibold), s.TextColor(t.Text))},
				}
				if f.Type != "" {
					spans = append(spans, ui.Span{Text: "  " + f.Type, Style: s.Of(s.FontSize(fieldSize), s.TextColor(t.TextMuted))})
				}
				if f.Key != "" {
					spans = append(spans, ui.Span{Text: "  " + f.Key, Style: s.Of(s.FontSize(fieldSize), s.FontWeight(s.Bold), s.TextColor(t.Accent))})
				}
				p.RichText(box.X+pad+8, fy+(lineH-lh)/2, 0, spans...)
			}
		}
	})
}

// erFieldLine 返回字段的纯文本表示，用于宽度测量。
func erFieldLine(f erField) string {
	line := f.Name
	if f.Type != "" {
		line += "  " + f.Type
	}
	if f.Key != "" {
		line += "  " + f.Key
	}
	return line
}

// erEndLabel 把 Mermaid ER 关系的端点标记转换为可读的基数文字。
func erEndLabel(mark string) string {
	switch mark {
	case "||":
		return "1"
	case "|o", "o|":
		return "0..1"
	case "o{", "}o":
		return "0..N"
	case "|{", "}|":
		return "1..N"
	}
	return mark
}

// drawERRelation 绘制一条关系：从两张卡片边缘接出的曲线、端点基数与关系名。
func drawERRelation(p *ui.Painter, t *ui.Theme, rel erRelation, a, b erBox, ox, oy, labelSize float32,
	measure func(text string, size float32, wt s.Weight) (float32, float32)) {
	ax, ay, aw, ah := ox+a.X, oy+a.Y, a.W, a.H
	bx, by, bw, bh := ox+b.X, oy+b.Y, b.W, b.H
	color := t.TextMuted
	// 自环：在卡片上方画一个小环
	if rel.Left == rel.Right {
		sx, sy := ax+aw*0.45, ay
		var path ui.Path
		path.MoveTo(sx, sy)
		path.CubeTo(sx-10, sy-26, sx+34, sy-26, sx+20, sy)
		p.StrokePath(&path, 1.5, color)
		erLabel(p, t, rel.Label, sx+24, sy-30, labelSize, measure, ox, oy)
		return
	}
	var sx, sy, ex, ey float32
	horizontal := true
	var path ui.Path
	switch {
	case aw > 0 && ax+aw <= bx:
		// b 在 a 右边
		sx, sy = ax+aw, ay+ah/2
		ex, ey = bx, by+bh/2
		dx := ex - sx
		path.MoveTo(sx, sy).CubeTo(sx+dx*0.45, sy, ex-dx*0.45, ey, ex, ey)
	case bx+bw <= ax:
		// b 在 a 左边
		sx, sy = ax, ay+ah/2
		ex, ey = bx+bw, by+bh/2
		dx := ex - sx
		path.MoveTo(sx, sy).CubeTo(sx+dx*0.45, sy, ex-dx*0.45, ey, ex, ey)
	default:
		horizontal = false
		if by >= ay+ah {
			sx, sy = ax+aw/2, ay+ah
			ex, ey = bx+bw/2, by
		} else if ay >= by+bh {
			sx, sy = ax+aw/2, ay
			ex, ey = bx+bw/2, by+bh
		} else {
			sx, sy = ax+aw, ay+ah/2
			ex, ey = bx, by+bh/2
			horizontal = true
		}
		dy := ey - sy
		if horizontal {
			dx := ex - sx
			path.MoveTo(sx, sy).CubeTo(sx+dx*0.45, sy, ex-dx*0.45, ey, ex, ey)
		} else {
			path.MoveTo(sx, sy).CubeTo(sx, sy+dy*0.45, ex, ey-dy*0.45, ex, ey)
		}
	}
	if rel.Dotted {
		// 虚线效果用短线段近似。
		dashes(p, &path, 5, 4, 1.5, color)
	} else {
		p.StrokePath(&path, 1.5, color)
	}
	// 端点基数文字
	small := s.Of(s.FontSize(labelSize), s.TextColor(t.TextMuted))
	drawEnd := func(text string, x, y float32, right bool) {
		if text == "" {
			return
		}
		w, h := measure(text, labelSize, s.Regular)
		if horizontal {
			if right {
				x += 4
			} else {
				x -= w + 4
			}
		} else if right {
			x -= w / 2
		} else {
			x -= w / 2
		}
		p.RichText(x, y-h/2, 0, ui.Span{Text: text, Style: small})
	}
	drawEnd(erEndLabel(rel.LeftMark), sx, sy, horizontal && (ex > sx || !horizontal))
	drawEnd(erEndLabel(rel.RightMark), ex, ey, !(horizontal && ex > sx))
	// 关系标签放在连线中点
	mx, my := (sx+ex)/2, (sy+ey)/2
	if rel.Label != "" {
		lw, lh := measure(rel.Label, labelSize, s.Regular)
		box := ui.Rect{X: mx - lw/2 - 5, Y: my - lh/2 - 2, W: lw + 10, H: lh + 4}
		p.Fill(box, t.Background, 4)
		p.RichText(mx-lw/2, my-lh/2, 0,
			ui.Span{Text: rel.Label, Style: s.Of(s.FontSize(labelSize), s.TextColor(t.TextMuted))})
	}
}

// erLabel 在指定位置绘制关系标签（用于自环）。
func erLabel(p *ui.Painter, t *ui.Theme, text string, x, y, size float32,
	measure func(text string, size float32, wt s.Weight) (float32, float32), ox, oy float32) {
	if text == "" {
		return
	}
	lw, lh := measure(text, size, s.Regular)
	p.RichText(x+ox-lw/2, y+oy, 0,
		ui.Span{Text: text, Style: s.Of(s.FontSize(size), s.TextColor(t.TextMuted))})
	_ = lh
}

// dashes 以虚线描边路径（on/off 为实线段与间隔长度）。
func dashes(p *ui.Painter, path *ui.Path, on, off, width float32, color s.Color) {
	path.Dash(0, on, off)
	p.StrokePath(path, width, color)
}
