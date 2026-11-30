package agent

import (
	"strings"
	"testing"
)

func TestParseBuildErrors(t *testing.T) {
	cases := []struct {
		name   string
		input  string
		expect []CodeError
	}{
		{
			name:  "Go 编译错误带列号",
			input: "internal/a/b.go:12:5: undefined: foo",
			expect: []CodeError{
				{File: "internal/a/b.go", Line: 12, Column: 5, Message: "undefined: foo"},
			},
		},
		{
			name:  "Go 编译错误不带列号",
			input: "main.go:3: syntax error",
			expect: []CodeError{
				{File: "main.go", Line: 3, Message: "syntax error"},
			},
		},
		{
			name:  "Windows 绝对路径",
			input: `C:\work\proj\foo.go:7:2: cannot use x`,
			expect: []CodeError{
				{File: `C:\work\proj\foo.go`, Line: 7, Column: 2, Message: "cannot use x"},
			},
		},
		{
			name:  "相对路径带 ./ 前缀",
			input: "./pkg/x.ts:10:4: Type 'a' is not assignable",
			expect: []CodeError{
				{File: "./pkg/x.ts", Line: 10, Column: 4, Message: "Type 'a' is not assignable"},
			},
		},
		{
			name:   "测试失败行与通过行不误报",
			input:  "--- FAIL: TestX (0.00s)\nok  \tpkg\t0.12s\nFAIL\tpkg [build failed]",
			expect: nil,
		},
		{
			name:  "重复错误去重",
			input: "a.go:1:2: boom\na.go:1:2: boom",
			expect: []CodeError{
				{File: "a.go", Line: 1, Column: 2, Message: "boom"},
			},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := ParseBuildErrors(tc.input)
			if len(got) != len(tc.expect) {
				t.Fatalf("数量不符: got %+v, want %+v", got, tc.expect)
			}
			for i := range got {
				if got[i] != tc.expect[i] {
					t.Fatalf("第 %d 条不符: got %+v, want %+v", i, got[i], tc.expect[i])
				}
			}
		})
	}
}

func TestFormatCodeErrors(t *testing.T) {
	got := formatCodeErrors([]CodeError{
		{File: "a.go", Line: 1, Column: 2, Message: "boom"},
		{File: "b.go", Line: 3, Message: "bang"},
	})
	want := "- a.go:1:2: boom\n- b.go:3: bang"
	if strings.TrimSpace(got) != want {
		t.Fatalf("格式不符:\n%s", got)
	}
}
