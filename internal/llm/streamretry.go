package llm

// 流式网络抖动恢复：模型输出中途断流（wsarecv、connection reset、unexpected EOF
// 等）时自动重新发起请求，并按已输出文本做前缀对齐，避免前端看到重复内容。
// 已出现工具调用后不再重连——重复的 tool call 会被执行两次，风险高于收益。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"strings"
	"time"

	"github.com/cloudwego/eino/components/model"
	"github.com/cloudwego/eino/schema"
)

const (
	defaultStreamRetries = 2
	streamRetryBaseDelay = 300 * time.Millisecond
	streamRetryMaxDelay  = 3 * time.Second
)

// WithStreamRetry 包装模型：流式读取遇到可恢复的网络错误时自动重连并继续输出。
// maxRetries<=0 时使用默认值。
func WithStreamRetry(cm model.ToolCallingChatModel, maxRetries int) model.ToolCallingChatModel {
	if cm == nil {
		return nil
	}
	if maxRetries <= 0 {
		maxRetries = defaultStreamRetries
	}
	return &streamRetryModel{inner: cm, maxRetries: maxRetries}
}

type streamRetryModel struct {
	inner      model.ToolCallingChatModel
	maxRetries int
}

func (m *streamRetryModel) Generate(ctx context.Context, in []*schema.Message, opts ...model.Option) (*schema.Message, error) {
	return m.inner.Generate(ctx, in, opts...)
}

func (m *streamRetryModel) WithTools(tools []*schema.ToolInfo) (model.ToolCallingChatModel, error) {
	inner, err := m.inner.WithTools(tools)
	if err != nil {
		return nil, err
	}
	return &streamRetryModel{inner: inner, maxRetries: m.maxRetries}, nil
}

func (m *streamRetryModel) Stream(ctx context.Context, in []*schema.Message,
	opts ...model.Option) (*schema.StreamReader[*schema.Message], error) {
	sr, err := m.inner.Stream(ctx, in, opts...)
	if err != nil {
		return nil, err
	}
	out, sw := schema.Pipe[*schema.Message](0)
	go m.pump(ctx, in, opts, sr, sw)
	return out, nil
}

// pump 消费内层流并转发到 out；遇到可恢复错误时重新发起请求并继续输出。
func (m *streamRetryModel) pump(ctx context.Context, in []*schema.Message, opts []model.Option,
	first *schema.StreamReader[*schema.Message], sw *schema.StreamWriter[*schema.Message]) {
	defer sw.Close()
	var (
		emitted     strings.Builder // 已转发给上层的正文
		pending     string          // 重连后本轮已读、尚未对齐的正文
		synced      bool            // 新一轮流是否已与已输出内容对齐
		sawToolCall bool
	)
	current := first
	attempt := 0
	for {
		chunk, err := current.Recv()
		if err == nil {
			if chunk == nil {
				continue
			}
			if len(chunk.ToolCalls) > 0 {
				sawToolCall = true
			}
			fresh := alignStreamContent(&emitted, &pending, &synced, chunk.Content)
			if fresh == "" && len(chunk.ToolCalls) == 0 && chunk.Content == "" {
				continue // 纯重复内容，不打扰前端
			}
			chunk.Content = fresh
			if sw.Send(chunk, nil) {
				current.Close()
				return
			}
			continue
		}
		current.Close()
		if errors.Is(err, io.EOF) {
			return // 正常结束
		}
		if ctx.Err() != nil || sawToolCall || attempt >= m.maxRetries || !retryableStreamError(err) {
			sw.Send(nil, err)
			return
		}
		attempt++
		if !sleepCtx(ctx, streamRetryDelay(attempt)) {
			sw.Send(nil, ctx.Err())
			return
		}
		next, e := m.inner.Stream(ctx, in, opts...)
		if e != nil {
			sw.Send(nil, fmt.Errorf("流式重连失败: %w", e))
			return
		}
		current = next
		pending = ""
		synced = false
	}
}

// alignStreamContent 把新流中的文本与已输出文本对齐：重连后模型会从头重新生成，
// 与已发送内容相同的前缀必须丢弃，否则前端会看到重复文字。出现分歧时按新内容
// 发送（可能重叠一小段，但不会丢内容）。
func alignStreamContent(emitted *strings.Builder, pending *string, synced *bool, content string) string {
	if content == "" {
		return ""
	}
	if *synced {
		emitted.WriteString(content)
		return content
	}
	*pending += content
	prior := emitted.String()
	if strings.HasPrefix(prior, *pending) {
		return "" // 仍在重放已发送内容
	}
	if strings.HasPrefix(*pending, prior) {
		fresh := (*pending)[len(prior):]
		emitted.WriteString(fresh)
		*pending = ""
		*synced = true
		return fresh
	}
	fresh := *pending
	emitted.WriteString(fresh)
	*pending = ""
	*synced = true
	return fresh
}

// retryableStreamError 判断是否为可重连的网络类流错误；取消、超时与正常 EOF 不重试。
func retryableStreamError(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, context.Canceled) || errors.Is(err, context.DeadlineExceeded) ||
		errors.Is(err, io.EOF) {
		return false
	}
	msg := strings.ToLower(err.Error())
	for _, s := range []string{
		"failed to receive stream chunk",
		"wsarecv", "wsasend",
		"connection reset", "connection was aborted", "connection aborted",
		"broken pipe", "unexpected eof", "i/o timeout", "connection refused",
		"stream error",
	} {
		if strings.Contains(msg, s) {
			return true
		}
	}
	return false
}

func streamRetryDelay(attempt int) time.Duration {
	if attempt < 1 {
		attempt = 1
	}
	d := min(streamRetryBaseDelay<<(attempt-1), streamRetryMaxDelay)
	return d
}

func sleepCtx(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
