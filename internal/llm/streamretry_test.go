package llm

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

// scriptedStreamModel 按调用次数返回预设流：先发 chunks（可选 tool call），
// 最后发 err（nil 表示正常结束）。
type scriptedStreamModel struct {
	scripts []streamScript
	calls   int
}

type streamScript struct {
	chunks   []string
	toolCall bool
	err      error
}

func (m *scriptedStreamModel) Generate(ctx context.Context, in []*schema.Message,
	opts ...model.Option) (*schema.Message, error) {
	return schema.AssistantMessage("", nil), nil
}

func (m *scriptedStreamModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	return m, nil
}

func (m *scriptedStreamModel) Stream(ctx context.Context, in []*schema.Message,
	opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	m.calls++
	idx := m.calls - 1
	if idx >= len(m.scripts) {
		idx = len(m.scripts) - 1
	}
	script := m.scripts[idx]
	sr, sw := schema.Pipe[*schema.Message](0)
	go func() {
		defer sw.Close()
		for _, c := range script.chunks {
			sw.Send(schema.AssistantMessage(c, nil), nil)
		}
		if script.toolCall {
			sw.Send(&schema.Message{Role: schema.Assistant, ToolCalls: []schema.ToolCall{{ID: "call-1"}}}, nil)
		}
		if script.err != nil {
			sw.Send(nil, script.err)
		}
	}()
	return sr, nil
}

// collectStream 读完整个流，返回拼接后的正文与终止错误。
func collectStream(t *testing.T, sr *schema.StreamReader[*schema.Message]) (string, error) {
	t.Helper()
	var sb strings.Builder
	for {
		msg, err := sr.Recv()
		if errors.Is(err, io.EOF) {
			return sb.String(), nil
		}
		if err != nil {
			return sb.String(), err
		}
		if msg != nil {
			sb.WriteString(msg.Content)
		}
	}
}

var errTestNetwork = errors.New("failed to receive stream chunk: read tcp 172.16.0.1:61118->103.220.64.100:443: wsarecv: An established connection was aborted by the software in your host machine")

// TestStreamRetryRecoversAfterNetworkDrop 断流后重连，并与已输出内容去重。
func TestStreamRetryRecoversAfterNetworkDrop(t *testing.T) {
	m := &scriptedStreamModel{scripts: []streamScript{
		{chunks: []string{"你好"}, err: errTestNetwork},
		{chunks: []string{"你好", "世界"}},
	}}
	cm := WithStreamRetry(m, 2)
	sr, err := cm.Stream(context.Background(), []*schema.Message{schema.UserMessage("hi")})
	if err != nil {
		t.Fatalf("Stream 失败: %v", err)
	}
	got, recvErr := collectStream(t, sr)
	if recvErr != nil {
		t.Fatalf("重连后应正常结束: %v", recvErr)
	}
	if got != "你好世界" {
		t.Fatalf("重连内容应去重，got %q", got)
	}
	if m.calls != 2 {
		t.Fatalf("应重连 1 次，got %d", m.calls)
	}
}

// TestStreamRetryStopsOnNonNetworkError 非网络错误不重连，已输出内容保留。
func TestStreamRetryStopsOnNonNetworkError(t *testing.T) {
	m := &scriptedStreamModel{scripts: []streamScript{
		{chunks: []string{"hi"}, err: errors.New("400 Bad Request: invalid model")},
	}}
	cm := WithStreamRetry(m, 2)
	sr, err := cm.Stream(context.Background(), []*schema.Message{schema.UserMessage("hi")})
	if err != nil {
		t.Fatalf("Stream 失败: %v", err)
	}
	got, recvErr := collectStream(t, sr)
	if recvErr == nil {
		t.Fatal("非网络错误应返回")
	}
	if got != "hi" {
		t.Fatalf("错误前内容应保留，got %q", got)
	}
	if m.calls != 1 {
		t.Fatalf("不应重连，got %d 次调用", m.calls)
	}
}

// TestStreamRetryStopsAfterToolCall 已出现 tool call 后不重连，避免工具被重复执行。
func TestStreamRetryStopsAfterToolCall(t *testing.T) {
	m := &scriptedStreamModel{scripts: []streamScript{
		{toolCall: true, err: errTestNetwork},
		{chunks: []string{"retry"}},
	}}
	cm := WithStreamRetry(m, 2)
	sr, err := cm.Stream(context.Background(), []*schema.Message{schema.UserMessage("hi")})
	if err != nil {
		t.Fatalf("Stream 失败: %v", err)
	}
	if _, recvErr := collectStream(t, sr); recvErr == nil {
		t.Fatal("tool call 后的断流应上抛错误")
	}
	if m.calls != 1 {
		t.Fatalf("tool call 后不应重连，got %d 次调用", m.calls)
	}
}

// TestStreamRetryGivesUpAfterMaxRetries 重试次数用尽后上抛最后一个错误。
func TestStreamRetryGivesUpAfterMaxRetries(t *testing.T) {
	m := &scriptedStreamModel{scripts: []streamScript{
		{chunks: []string{"a"}, err: errTestNetwork},
		{err: errTestNetwork},
		{err: errTestNetwork},
	}}
	cm := WithStreamRetry(m, 2)
	sr, err := cm.Stream(context.Background(), []*schema.Message{schema.UserMessage("hi")})
	if err != nil {
		t.Fatalf("Stream 失败: %v", err)
	}
	if _, recvErr := collectStream(t, sr); recvErr == nil {
		t.Fatal("重试耗尽后应返回错误")
	}
	if m.calls != 3 {
		t.Fatalf("应尝试 1 次 + 重试 2 次，got %d", m.calls)
	}
}

// TestRetryableStreamError 网络类错误可重连，取消/超时/业务错误不重连。
func TestRetryableStreamError(t *testing.T) {
	cases := []struct {
		err  error
		want bool
	}{
		{errTestNetwork, true},
		{errors.New("read tcp: connection reset by peer"), true},
		{errors.New("unexpected EOF"), true},
		{errors.New("i/o timeout"), true},
		{errors.New("400 Bad Request"), false},
		{context.Canceled, false},
		{context.DeadlineExceeded, false},
		{io.EOF, false},
	}
	for _, c := range cases {
		if got := retryableStreamError(c.err); got != c.want {
			t.Fatalf("retryableStreamError(%v) = %v, want %v", c.err, got, c.want)
		}
	}
}
