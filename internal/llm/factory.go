// Package llm 模型工厂：按配置构建 Eino ChatModel（OpenAI 兼容协议）。
// 每个 Agent 构建模型时携带唯一 Agent ID，注入请求体自定义字段 agent_id，
// 用于供应商侧限流归因、调用追踪与成本核算。
package llm

import (
	"context"
	"fmt"
	"time"

	openaimodel "github.com/cloudwego/eino-ext/components/model/openai"
	"github.com/cloudwego/eino/components/model"

	"ai-dog-agent/internal/config"
)

// BodyAgentIDField Agent 唯一 ID 在请求体中的自定义字段名
// （经 OpenAI 兼容协议的扩展字段随每次 chat.completions 请求上送）。
const BodyAgentIDField = "agent_id"

// BodyUserIDField 所属用户 ID 在请求体中的自定义字段名（work agent 统一为主 Agent ID，空时回退 agentID）。
const BodyUserIDField = "user_id"

// BodyStreamOptionsField 流式请求选项字段；显式开启 IncludeUsage 时注入
// stream_options.include_usage=true，否则部分端点末尾不返回 usage，预算无法核算。
const BodyStreamOptionsField = "stream_options"

// defaultModelTimeout 单次模型请求的默认超时（网络挂起时避免无限等待）。
const defaultModelTimeout = 300 * time.Second

// modelTimeout 返回配置的请求超时；0 或负值使用默认 300s。
func modelTimeout(mc config.ModelConfig) time.Duration {
	if mc.TimeoutSeconds <= 0 {
		return defaultModelTimeout
	}
	return time.Duration(mc.TimeoutSeconds) * time.Second
}

// extraFields 构造请求体扩展字段。
// DisableExtraFields 为 true 时整体不注入（严格的 OpenAI 兼容端点会拒绝未知字段）。
// agentID/userID 分别注入：主 Agent 两者相同，work agent 的 userID 统一为主 Agent ID；
// userID 为空时回退 agentID。IncludeUsage 显式开启时注入 stream_options.include_usage。
func extraFields(mc config.ModelConfig, agentID, userID string) map[string]any {
	extra := map[string]any{}
	if mc.DisableExtraFields {
		return extra
	}
	if agentID != "" {
		if userID == "" {
			userID = agentID
		}
		extra[BodyAgentIDField] = agentID
		extra[BodyUserIDField] = userID
	}
	if mc.IncludeUsage != nil && *mc.IncludeUsage {
		extra[BodyStreamOptionsField] = map[string]any{"include_usage": true}
	}
	return extra
}

// BuildModel 根据模型配置构建 eino ChatModel；agentID 非空时注入请求体。
// agentID 标识调用方 Agent，userID 标识所属用户（work agent 统一为主 Agent ID）。
func BuildModel(ctx context.Context, mc config.ModelConfig, agentID, userID string) (model.ToolCallingChatModel, error) {
	if mc.APIKey == "" {
		return nil, fmt.Errorf("模型 %q 缺少 API Key", mc.Name)
	}
	if mc.Model == "" {
		return nil, fmt.Errorf("模型 %q 缺少 Model ID", mc.Name)
	}
	cm, err := openaimodel.NewChatModel(ctx, &openaimodel.ChatModelConfig{
		APIKey:      mc.APIKey,
		BaseURL:     mc.BaseURL, // 非空时切换到自定义 OpenAI 兼容端点
		Model:       mc.Model,
		Timeout:     modelTimeout(mc),
		ExtraFields: extraFields(mc, agentID, userID),
	})
	if err != nil {
		return nil, fmt.Errorf("初始化模型失败(%s): %w", mc.Name, err)
	}
	return cm, nil
}
