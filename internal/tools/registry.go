package tools

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/cloudwego/eino/components/tool"
	"github.com/cloudwego/eino/components/tool/utils"

	"ai-dog-agent/internal/indexer/treesitter"
	"ai-dog-agent/internal/workspace"
)

// ---------- 工具参数结构（JSON Schema 由 eino InferTool 自动生成） ----------

type readArgs struct {
	Path   string `json:"path" jsonschema:"相对 workspace 的文件路径"`
	Offset int    `json:"offset,omitempty" jsonschema:"起始行号(从1开始,0表示从头)"`
	Limit  int    `json:"limit,omitempty" jsonschema:"读取行数(0表示默认2000)"`
}

type listArgs struct {
	Dir       string `json:"dir" jsonschema:"相对 workspace 的目录,为空表示根目录"`
	Recursive bool   `json:"recursive,omitempty" jsonschema:"是否递归列出子目录"`
	Max       int    `json:"max,omitempty" jsonschema:"结果上限(默认500)"`
}

type searchArgs struct {
	Pattern    string `json:"pattern" jsonschema:"检索内容(字面串或正则)"`
	Glob       string `json:"glob,omitempty" jsonschema:"文件 glob，支持路径与 **（如 internal/**/*.go）；空为全部"`
	IsRegex    bool   `json:"is_regex,omitempty" jsonschema:"pattern 是否为正则"`
	IgnoreCase bool   `json:"ignore_case,omitempty" jsonschema:"是否忽略大小写"`
	MaxCount   int    `json:"max_results,omitempty" jsonschema:"结果上限(默认100)"`
}

type searchSymbolsArgs struct {
	Pattern  string `json:"pattern" jsonschema:"符号名称子串(空为全部)"`
	Kind     string `json:"kind,omitempty" jsonschema:"符号类型: func/method/class/interface/struct/type/enum/trait/protocol/module"`
	Language string `json:"language,omitempty" jsonschema:"语言过滤: go/typescript/tsx/javascript/python/rust/java/c/cpp/csharp/kotlin/swift/ruby/php/bash"`
	MaxCount int    `json:"max_results,omitempty" jsonschema:"结果上限(默认100)"`
}

// NoArgs 空参数结构（无参数工具使用）。
type NoArgs struct{}

// emptySearchHint 检索无命中时给出纠错建议，避免模型用相同参数反复重试。
func emptySearchHint(a searchArgs) string {
	var sb strings.Builder
	sb.WriteString("未找到匹配内容。请检查并调整后再试：")
	if a.IsRegex {
		sb.WriteString("1) 正则按 RE2 语法书写（如 ^func  匹配行首函数定义，避免 [^t]ype 这类无效字符类）；")
	} else {
		sb.WriteString("1) 当前按字面量匹配，正则请设 is_regex=true；")
	}
	if a.Glob != "" {
		sb.WriteString("2) glob 匹配相对路径且支持 **（按目录用 internal/**/*.go，或省略 glob 检索全部）；")
	} else {
		sb.WriteString("2) 可缩小范围：加 glob（如 internal/**/*.go）；")
	}
	sb.WriteString("3) 查找函数/类型/方法定义改用 search_symbols；不要用完全相同的参数重复检索。")
	return sb.String()
}

// ReadOnlyToolset 构建只读工具集（免审批）：
// read_file / list_files / search_code / search_symbols / git_diff / git_status。
func ReadOnlyToolset(ws *workspace.Manager) []tool.BaseTool {
	toolList, err := buildAll(ws)
	if err != nil {
		// InferTool 仅在参数结构非法时报错；此处不可恢复，直接 panic 提示
		panic(fmt.Sprintf("构建只读工具集失败: %v", err))
	}
	return toolList
}

func buildAll(ws *workspace.Manager) ([]tool.BaseTool, error) {
	var toolList []tool.BaseTool

	readFileTool, err := utils.InferTool("read_file",
		"读取 workspace 内文本文件内容（带行号）。大文件用 offset/limit 分页。",
		func(ctx context.Context, a readArgs) (string, error) {
			out, err := ReadFile(ws, a.Path, a.Offset, a.Limit)
			if err != nil && errors.Is(err, workspace.ErrOutsideWorkspace) {
				// 只读工具越界属于可预期的业务失败：返回提示而不是 error，
				// 避免 Eino 把整轮工具调用判为 NodeRunError 并中断对话。
				return fmt.Sprintf("拒绝读取 %s：路径不在当前工作区（workspace）内。工作区文件可直接读取；依赖库源码请用 run_shell 执行 `go doc <包>`，或在 workspace 内用 search_code 查找。", a.Path), nil
			}
			return out, err
		})
	if err != nil {
		return nil, err
	}
	toolList = append(toolList, readFileTool)

	listFilesTool, err := utils.InferTool("list_files",
		"列出 workspace 内目录内容。recursive 为 true 时递归；忽略 .git/node_modules/dist/vendor 等。",
		func(ctx context.Context, a listArgs) (string, error) {
			dir := a.Dir
			if dir == "" {
				dir = "."
			}
			entries, err := ListFiles(ws, dir, a.Recursive, a.Max)
			if err != nil {
				if errors.Is(err, workspace.ErrOutsideWorkspace) {
					return fmt.Sprintf("拒绝访问 %s：路径不在当前工作区（workspace）内。", dir), nil
				}
				return "", err
			}
			var out strings.Builder
			fmt.Fprintf(&out, "共 %d 项:\n", len(entries))
			for _, e := range entries {
				if e.IsDir {
					out.WriteString("[目录] ")
					out.WriteString(e.Path)
					out.WriteString("\n")
				} else {
					fmt.Fprintf(&out, "%8d  %s\n", e.Size, e.Path)
				}
			}
			return out.String(), nil
		})
	if err != nil {
		return nil, err
	}
	toolList = append(toolList, listFilesTool)

	searchCodeTool, err := utils.InferTool("search_code",
		"在 workspace 内按行检索代码，返回 文件:行号:内容（命中尽量附带所属符号）。"+
			"is_regex=false 按字面量匹配；is_regex=true 按 RE2 正则匹配（如 ^func 匹配行首函数定义）。"+
			"glob 匹配相对路径且支持 **（如 internal/**/*.go），省略则检索全部文件；默认忽略 .git/node_modules/dist/vendor 等。"+
			"查找函数/类型/方法定义优先用 search_symbols；不要用相同参数重复调用。",
		func(ctx context.Context, a searchArgs) (string, error) {
			hits, err := SearchCodeWith(ctx, ws, SearchOptions{
				Pattern:    a.Pattern,
				Glob:       a.Glob,
				IsRegex:    a.IsRegex,
				IgnoreCase: a.IgnoreCase,
				MaxResults: a.MaxCount,
			})
			if err != nil {
				return "", err
			}
			if len(hits) == 0 {
				return emptySearchHint(a), nil
			}
			var out strings.Builder
			out.WriteString(fmt.Sprintf("共 %d 处命中:\n", len(hits)))
			if len(hits) >= normalizeMaxResults(a.MaxCount) {
				out.WriteString("（已达到结果上限，可能还有更多命中）\n")
			}
			for _, h := range hits {
				if h.Symbol != "" {
					out.WriteString(fmt.Sprintf("%s:%d: %s  [%s %s L%d-L%d]\n",
						h.File, h.Line, h.Text, h.Kind, h.Symbol, h.StartLine, h.EndLine))
					continue
				}
				out.WriteString(fmt.Sprintf("%s:%d: %s\n", h.File, h.Line, h.Text))
			}
			return out.String(), nil
		})
	if err != nil {
		return nil, err
	}
	toolList = append(toolList, searchCodeTool)

	searchSymbolsTool, err := utils.InferTool("search_symbols",
		"按名称/类型检索代码符号（函数/方法/类/接口/结构体等），跨语言。返回 文件:行号 类型 名称。",
		func(ctx context.Context, a searchSymbolsArgs) (string, error) {
			root := ws.Root()
			if root == "" {
				return "", workspace.ErrNoWorkspace
			}
			idx := treesitter.ForWorkspace(root)
			_ = idx.EnsureFresh(ctx) // 刷新失败时使用已有缓存
			syms := idx.SearchSymbols(a.Pattern, treesitter.SymbolKind(a.Kind), a.Language, a.MaxCount)
			if len(syms) == 0 {
				return "未找到匹配符号", nil
			}
			var sb strings.Builder
			fmt.Fprintf(&sb, "共 %d 个符号:\n", len(syms))
			for _, s := range syms {
				recv := ""
				if s.Recv != "" {
					recv = " (" + s.Recv + ")"
				}
				fmt.Fprintf(&sb, "%s:%d %s %s%s [%s]\n", s.File, s.Line, s.Kind, s.Name, recv, s.Language)
			}
			return sb.String(), nil
		})
	if err != nil {
		return nil, err
	}
	toolList = append(toolList, searchSymbolsTool)

	gitDiffTool, err := utils.InferTool("git_diff",
		"查看 workspace 相对 HEAD 的未提交变更 diff。",
		func(ctx context.Context, _ NoArgs) (string, error) {
			return GitDiff(ws)
		})
	if err != nil {
		return nil, err
	}
	toolList = append(toolList, gitDiffTool)

	gitStatusTool, err := utils.InferTool("git_status",
		"查看 workspace 的 git 状态（porcelain 格式）。",
		func(ctx context.Context, _ NoArgs) (string, error) {
			return GitStatus(ws)
		})
	if err != nil {
		return nil, err
	}
	toolList = append(toolList, gitStatusTool)

	return toolList, nil
}
