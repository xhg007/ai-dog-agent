package nativeui

import (
	"strings"
	"unicode"
	"unicode/utf8"

	s "github.com/egoist/mygo/style"
	"github.com/egoist/mygo/ui"
	"github.com/egoist/mygo/ui/markdown"
	"github.com/egoist/mygo/ui/markdown/parser"
)

// enableMath 在 Markdown 渲染选项上启用数学公式：解析 $$...$$ / \[...\] 块级公式
// 与 $...$ / \(...\) 行内公式，并把 TeX 转成易读的 Unicode 文本显示。
func enableMath(o *markdown.Options) {
	if o == nil {
		return
	}
	if o.Extensions == 0 {
		o.Extensions = parser.Default
	}
	o.Extensions |= parser.ExtDollarMath
	o.Math = mathBlockView
	o.InlineMath = mathInlineView
}

// mathBlockView 渲染块级数学公式（居中显示转换后的文本）。
func mathBlockView(tex string) {
	text := texToUnicode(tex)
	if text == "" {
		return
	}
	ui.Column().Style(s.Width(s.Fill), s.Align(s.Center), s.Padding(4, 0)).Children(func() {
		ui.Text(text).Style(s.FontSize(13), s.TextColor(s.Palette.Text))
	})
}

// mathInlineView 把行内公式渲染为与正文同字号的文本对象（随文字换行，复制为转换后的文本）。
func mathInlineView(tex string, size float32) (markdown.InlineObject, bool) {
	text := strings.TrimSpace(strings.ReplaceAll(texToUnicode(tex), "\n", " "))
	if text == "" {
		return markdown.InlineObject{}, false
	}
	attr := s.Of(s.FontSize(size), s.TextColor(s.Palette.Text))
	width, height := float32(len([]rune(text)))*size*0.6, size*1.3
	if c := ui.Current(); c != nil {
		if l := c.ShapeText(text, attr, 0); l != nil && l.Width > 0 {
			width, height = l.Width, l.Height
		}
	}
	span := ui.Span{Text: text, Style: attr}
	return markdown.InlineObject{
		Width:  width,
		Height: height * 0.8,
		Depth:  height * 0.2,
		Draw: func(p *ui.Painter, r ui.Rect) {
			p.RichText(r.X, r.Y, 0, span)
		},
	}, true
}

// texToUnicode 把简化的 TeX 数学公式转换为易读的 Unicode 文本：
// 支持希腊字母与常用符号、上下标、分式、根号、文本命令、\left/\right、间距与换行；
// 未知命令去掉反斜杠保留命令名。复杂 TeX 排版（分数线、矩阵对齐等）不在此实现。
func texToUnicode(tex string) string {
	p := &texParser{s: strings.TrimSpace(tex)}
	return normalizeTexSpace(p.parseUntil(0))
}

type texParser struct {
	s string
	i int
}

func (p *texParser) parseUntil(stop byte) string {
	var b strings.Builder
	for p.i < len(p.s) {
		c := p.s[p.i]
		if stop != 0 && c == stop {
			return b.String()
		}
		switch c {
		case '}':
			p.i++ // 多余的右括号跳过
		case '{':
			p.i++
			b.WriteString(p.parseUntil('}'))
			if p.i < len(p.s) && p.s[p.i] == '}' {
				p.i++
			}
		case '^', '_':
			p.i++
			arg := strings.TrimSpace(p.parseArg())
			b.WriteString(texScript(arg, c == '^'))
		case '\\':
			b.WriteString(p.parseCommand())
		case '~', '&':
			b.WriteByte(' ')
			p.i++
		case '\n', '\r', '\t':
			b.WriteByte(' ')
			p.i++
		default:
			b.WriteByte(c)
			p.i++
		}
	}
	return b.String()
}

// parseArg 读取一个参数：{...} 分组、\命令 或单个字符。
func (p *texParser) parseArg() string {
	p.skipSpaces()
	if p.i >= len(p.s) {
		return ""
	}
	if p.s[p.i] == '{' {
		p.i++
		out := p.parseUntil('}')
		if p.i < len(p.s) && p.s[p.i] == '}' {
			p.i++
		}
		return out
	}
	if p.s[p.i] == '\\' {
		return p.parseCommand()
	}
	r, size := utf8.DecodeRuneInString(p.s[p.i:])
	p.i += size
	return string(r)
}

func (p *texParser) parseCommand() string {
	p.i++ // 跳过反斜杠
	name := p.readCommandName()
	switch name {
	case "frac", "dfrac", "tfrac":
		a := p.parseArg()
		b := p.parseArg()
		return wrapExpr(a) + "/" + wrapExpr(b)
	case "sqrt":
		root := ""
		p.skipSpaces()
		if p.i < len(p.s) && p.s[p.i] == '[' {
			if j := strings.IndexByte(p.s[p.i:], ']'); j > 0 {
				root = strings.TrimSpace(p.s[p.i+1 : p.i+j])
				p.i += j + 1
			}
		}
		x := p.parseArg()
		if root != "" {
			return texScript(root, true) + "√" + wrapExpr(x)
		}
		return "√" + wrapExpr(x)
	case "text", "mbox", "textbf", "textit", "operatorname",
		"mathrm", "mathbf", "mathit", "mathsf", "mathtt",
		"mathcal", "mathscr", "mathfrak", "mathbb":
		return p.parseArg()
	case "left", "right":
		return p.parseDelimiter()
	case "begin", "end":
		_ = p.parseArg()
		return ""
	case "pmod":
		return " (mod " + p.parseArg() + ")"
	case "displaystyle", "textstyle", "scriptstyle", "scriptscriptstyle",
		"limits", "nolimits", "notag", "nonumber":
		return ""
	}
	if v, ok := texSymbols[name]; ok {
		return v
	}
	return name
}

func (p *texParser) parseDelimiter() string {
	p.skipSpaces()
	if p.i >= len(p.s) {
		return ""
	}
	if p.s[p.i] == '\\' {
		p.i++
		name := p.readCommandName()
		if v, ok := texSymbols[name]; ok {
			return v
		}
		return name
	}
	if p.s[p.i] == '.' {
		p.i++
		return ""
	}
	r, size := utf8.DecodeRuneInString(p.s[p.i:])
	p.i += size
	return string(r)
}

func (p *texParser) readCommandName() string {
	if p.i >= len(p.s) {
		return ""
	}
	if isASCIILetter(p.s[p.i]) {
		start := p.i
		for p.i < len(p.s) && isASCIILetter(p.s[p.i]) {
			p.i++
		}
		return p.s[start:p.i]
	}
	r, size := utf8.DecodeRuneInString(p.s[p.i:])
	p.i += size
	return string(r)
}

func (p *texParser) skipSpaces() {
	for p.i < len(p.s) {
		switch p.s[p.i] {
		case ' ', '\t', '\n', '\r':
			p.i++
		default:
			return
		}
	}
}

func isASCIILetter(c byte) bool {
	return c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z'
}

// wrapExpr 在表达式含运算符或空格时加括号（分式/根号的操作数）。
func wrapExpr(s string) string {
	s = strings.TrimSpace(s)
	if s == "" {
		return ""
	}
	if strings.ContainsAny(s, " +-−=×÷·/,<>≤≥≠") {
		return "(" + s + ")"
	}
	return s
}

// texScript 把上下标内容转换为 Unicode 上下标字符；不可映射时回退为 ^(...) / _(...)。
func texScript(s string, sup bool) string {
	if s == "" {
		return ""
	}
	table, prefix := subScripts, "_("
	if sup {
		table, prefix = supScripts, "^("
	}
	var b strings.Builder
	ok := true
	for _, r := range s {
		if r == ' ' {
			continue
		}
		if t, found := table[r]; found {
			b.WriteString(t)
			continue
		}
		ok = false
		break
	}
	if ok {
		return b.String()
	}
	if runes := []rune(s); len(runes) == 1 && !unicode.IsLetter(runes[0]) && !unicode.IsDigit(runes[0]) {
		return s
	}
	return prefix + s + ")"
}

// normalizeTexSpace 把连续空白压成一个空格，保留换行并去掉行尾空格。
func normalizeTexSpace(s string) string {
	var b strings.Builder
	space := false
	for _, r := range s {
		switch r {
		case ' ', '\t':
			if !space {
				b.WriteRune(' ')
			}
			space = true
		case '\n':
			str := strings.TrimRight(b.String(), " ")
			b.Reset()
			b.WriteString(str)
			b.WriteByte('\n')
			space = true
		default:
			space = false
			b.WriteRune(r)
		}
	}
	return strings.TrimSpace(b.String())
}

var supScripts = map[rune]string{
	'0': "⁰", '1': "¹", '2': "²", '3': "³", '4': "⁴", '5': "⁵", '6': "⁶", '7': "⁷", '8': "⁸", '9': "⁹",
	'+': "⁺", '-': "⁻", '−': "⁻", '=': "⁼", '(': "⁽", ')': "⁾",
	'a': "ᵃ", 'b': "ᵇ", 'c': "ᶜ", 'd': "ᵈ", 'e': "ᵉ", 'f': "ᶠ", 'g': "ᵍ", 'h': "ʰ", 'i': "ⁱ",
	'j': "ʲ", 'k': "ᵏ", 'l': "ˡ", 'm': "ᵐ", 'n': "ⁿ", 'o': "ᵒ", 'p': "ᵖ", 'r': "ʳ", 's': "ˢ",
	't': "ᵗ", 'u': "ᵘ", 'v': "ᵛ", 'w': "ʷ", 'x': "ˣ", 'y': "ʸ", 'z': "ᶻ",
	'A': "ᴬ", 'B': "ᴮ", 'D': "ᴰ", 'E': "ᴱ", 'G': "ᴳ", 'H': "ᴴ", 'I': "ᴵ", 'J': "ᴶ", 'K': "ᴷ",
	'L': "ᴸ", 'M': "ᴹ", 'N': "ᴺ", 'O': "ᴼ", 'P': "ᴾ", 'R': "ᴿ", 'T': "ᵀ", 'U': "ᵁ", 'V': "ⱽ", 'W': "ᵂ",
	'′': "′", '*': "⁎",
}

var subScripts = map[rune]string{
	'0': "₀", '1': "₁", '2': "₂", '3': "₃", '4': "₄", '5': "₅", '6': "₆", '7': "₇", '8': "₈", '9': "₉",
	'+': "₊", '-': "₋", '−': "₋", '=': "₌", '(': "₍", ')': "₎",
	'a': "ₐ", 'e': "ₑ", 'h': "ₕ", 'i': "ᵢ", 'j': "ⱼ", 'k': "ₖ", 'l': "ₗ", 'm': "ₘ", 'n': "ₙ",
	'o': "ₒ", 'p': "ₚ", 'r': "ᵣ", 's': "ₛ", 't': "ₜ", 'u': "ᵤ", 'v': "ᵥ", 'x': "ₓ",
}

var texSymbols = map[string]string{
	// 希腊字母
	"alpha": "α", "beta": "β", "gamma": "γ", "delta": "δ", "epsilon": "ε", "varepsilon": "ε",
	"zeta": "ζ", "eta": "η", "theta": "θ", "vartheta": "ϑ", "iota": "ι", "kappa": "κ",
	"lambda": "λ", "mu": "μ", "nu": "ν", "xi": "ξ", "omicron": "ο", "pi": "π", "varpi": "ϖ",
	"rho": "ρ", "varrho": "ϱ", "sigma": "σ", "varsigma": "ς", "tau": "τ", "upsilon": "υ",
	"phi": "φ", "varphi": "φ", "chi": "χ", "psi": "ψ", "omega": "ω",
	"Alpha": "Α", "Beta": "Β", "Gamma": "Γ", "Delta": "Δ", "Epsilon": "Ε", "Zeta": "Ζ",
	"Eta": "Η", "Theta": "Θ", "Iota": "Ι", "Kappa": "Κ", "Lambda": "Λ", "Mu": "Μ", "Nu": "Ν",
	"Xi": "Ξ", "Omicron": "Ο", "Pi": "Π", "Rho": "Ρ", "Sigma": "Σ", "Tau": "Τ", "Upsilon": "Υ",
	"Phi": "Φ", "Chi": "Χ", "Psi": "Ψ", "Omega": "Ω",
	// 运算符与关系符
	"pm": "±", "mp": "∓", "times": "×", "div": "÷", "cdot": "·", "ast": "∗", "star": "⋆",
	"leq": "≤", "le": "≤", "geq": "≥", "ge": "≥", "neq": "≠", "ne": "≠", "approx": "≈",
	"equiv": "≡", "sim": "∼", "simeq": "≃", "cong": "≅", "propto": "∝",
	"infty": "∞", "partial": "∂", "nabla": "∇", "sum": "∑", "prod": "∏", "int": "∫",
	"iint": "∬", "iiint": "∭", "oint": "∮",
	"to": "→", "rightarrow": "→", "leftarrow": "←", "gets": "←", "leftrightarrow": "↔",
	"Rightarrow": "⇒", "Leftarrow": "⇐", "Leftrightarrow": "⇔", "mapsto": "↦",
	"implies": "⇒", "iff": "⇔", "uparrow": "↑", "downarrow": "↓",
	"in": "∈", "notin": "∉", "ni": "∋", "subset": "⊂", "subseteq": "⊆",
	"supset": "⊃", "supseteq": "⊇", "cup": "∪", "cap": "∩", "emptyset": "∅", "varnothing": "∅",
	"forall": "∀", "exists": "∃", "nexists": "∄",
	"neg": "¬", "lnot": "¬", "land": "∧", "lor": "∨", "wedge": "∧", "vee": "∨",
	"oplus": "⊕", "otimes": "⊗", "perp": "⊥", "parallel": "∥", "angle": "∠",
	"triangle": "△", "square": "□", "blacksquare": "■", "diamond": "◊",
	"ldots": "…", "dots": "…", "cdots": "⋯", "vdots": "⋮", "ddots": "⋱",
	"ell": "ℓ", "hbar": "ℏ", "Re": "ℜ", "Im": "ℑ", "aleph": "ℵ",
	"deg": "°", "degree": "°", "prime": "′",
	// 函数名（正体直接输出）
	"sin": "sin", "cos": "cos", "tan": "tan", "cot": "cot", "sec": "sec", "csc": "csc",
	"arcsin": "arcsin", "arccos": "arccos", "arctan": "arctan",
	"sinh": "sinh", "cosh": "cosh", "tanh": "tanh",
	"log": "log", "ln": "ln", "lg": "lg", "exp": "exp", "lim": "lim",
	"max": "max", "min": "min", "sup": "sup", "inf": "inf", "det": "det", "dim": "dim",
	"gcd": "gcd", "mod": "mod", "bmod": "mod",
	// 间距与转义字符
	",": " ", ";": " ", ":": " ", "!": "", " ": " ", "quad": " ", "qquad": "  ",
	"enspace": " ", "thinspace": " ",
	"{": "{", "}": "}", "%": "%", "_": "_", "&": "&", "#": "#", "$": "$", "|": "‖",
	"\\":     "\n",
	"langle": "⟨", "rangle": "⟩", "lfloor": "⌊", "rfloor": "⌋",
	"lceil": "⌈", "rceil": "⌉",
}
