package nativeui

// 常用模型供应商预设。
//
// 数据核对日期：2026-11-27。Base URL 与模型 ID 来自各家官方文档：
//   - DeepSeek: https://api-docs.deepseek.com/zh-cn/quick_start/pricing
//   - 阿里云百炼: https://help.aliyun.com/zh/model-studio/getting-started/models
//   - 智谱 GLM: https://docs.bigmodel.cn/cn/guide/start/model-overview
//   - Kimi: https://platform.kimi.com/docs/models
//   - 火山方舟: https://ark.volcengine.com/docs/model-list
//   - 硅基流动: https://docs.siliconflow.cn/cn/userguide/capabilities/text-generation
//   - OpenAI: 官方 models 页面被网络策略拦截，候选来自公开聚合目录，建议用「检测模型」核对。
//
// 模型迭代很快：预设只是起点，添加后仍可通过「检测模型」拉取账号当前可用模型。

type presetModel struct {
	ID            string
	Name          string
	Note          string
	Recommended   bool
	ContextWindow int
}

type providerPreset struct {
	ID      string
	Name    string
	BaseURL string
	DocsURL string
	Note    string
	Models  []presetModel
}

var providerPresets = []providerPreset{
	{
		ID:      "deepseek",
		Name:    "DeepSeek",
		BaseURL: "https://api.deepseek.com",
		DocsURL: "https://api-docs.deepseek.com/zh-cn/quick_start/pricing",
		Note:    "旧模型 deepseek-chat / deepseek-reasoner 已停用；当前为 V4.1 Flash 与 V4 Pro。",
		Models: []presetModel{
			{ID: "deepseek-flash", Name: "DeepSeek V4.1 Flash", Note: "快速、支持视觉，推荐", Recommended: true, ContextWindow: 1000000},
			{ID: "deepseek-v4-pro", Name: "DeepSeek V4 Pro", Note: "复杂推理", ContextWindow: 1000000},
		},
	},
	{
		ID:      "dashscope",
		Name:    "阿里云百炼（通义千问）",
		BaseURL: "https://dashscope.aliyuncs.com/compatible-mode/v1",
		DocsURL: "https://help.aliyun.com/zh/model-studio/getting-started/models",
		Note:    "官方推荐业务空间专属域名 https://{WorkspaceId}.cn-beijing.maas.aliyuncs.com/compatible-mode/v1；通用域名仍可用，API Key 需与地域匹配。",
		Models: []presetModel{
			{ID: "qwen4-max", Name: "Qwen4 Max", Note: "复杂推理与编程，推荐", Recommended: true},
			{ID: "qwen3.7-plus", Name: "Qwen3.7 Plus", Note: "性能、速度与成本均衡"},
			{ID: "qwen3.8-flash", Name: "Qwen3.8 Flash", Note: "快速且低成本"},
		},
	},
	{
		ID:      "glm",
		Name:    "智谱 GLM",
		BaseURL: "https://open.bigmodel.cn/api/paas/v4",
		DocsURL: "https://docs.bigmodel.cn/cn/guide/models/overview",
		Note:    "GLM-5.4 尚未开放 API；预设使用已开放的 GLM-5.3 系列。",
		Models: []presetModel{
			{ID: "glm-5.3", Name: "GLM-5.3", Note: "旗舰，编程与 Agent，推荐", Recommended: true, ContextWindow: 1000000},
			{ID: "glm-5.3-flash", Name: "GLM-5.3 Flash", Note: "原生多模态，快速", ContextWindow: 1000000},
			{ID: "glm-5.2", Name: "GLM-5.2", Note: "长程任务", ContextWindow: 1000000},
			{ID: "glm-4.7", Name: "GLM-4.7", Note: "通用对话与推理", ContextWindow: 200000},
		},
	},
	{
		ID:      "kimi",
		Name:    "Kimi（月之暗面）",
		BaseURL: "https://api.moonshot.cn/v1",
		DocsURL: "https://platform.kimi.com/docs/models",
		Note:    "K2.7 及更早模型已下线或即将下线；预设当前 K3.1 / K3。",
		Models: []presetModel{
			{ID: "kimi-k3.1-pro", Name: "Kimi K3.1 Pro", Note: "旗舰，1M 上下文，推荐", Recommended: true, ContextWindow: 1000000},
			{ID: "kimi-k3.1-pro-highspeed", Name: "Kimi K3.1 Pro 高速版", Note: "约 2-3 倍速度"},
			{ID: "kimi-k3", Name: "Kimi K3", Note: "上一代旗舰", ContextWindow: 1000000},
		},
	},
	{
		ID:      "ark",
		Name:    "火山方舟（豆包）",
		BaseURL: "https://ark.cn-beijing.volces.com/api/v3",
		DocsURL: "https://ark.volcengine.com/docs/model-list",
		Note:    "模型 ID 含版本后缀；需先在方舟控制台开通对应模型。",
		Models: []presetModel{
			{ID: "doubao-seed-2-1-pro-260915", Name: "Doubao Seed 2.1 Pro", Note: "旗舰，1M 上下文，推荐", Recommended: true, ContextWindow: 1024000},
			{ID: "doubao-seed-2-1-lite-260915", Name: "Doubao Seed 2.1 Lite", Note: "高并发，快速", ContextWindow: 1024000},
			{ID: "doubao-seed-2-1-turbo-260628", Name: "Doubao Seed 2.1 Turbo", Note: "低延迟", ContextWindow: 256000},
			{ID: "doubao-seed-evolving", Name: "Doubao Seed Evolving", Note: "快速迭代模型", ContextWindow: 1024000},
		},
	},
	{
		ID:      "siliconflow",
		Name:    "硅基流动 SiliconFlow",
		BaseURL: "https://api.siliconflow.cn/v1",
		DocsURL: "https://cloud.siliconflow.cn/models",
		Note:    "聚合多家中立模型，模型 ID 以模型广场为准；建议添加后用「检测模型」刷新。",
		Models: []presetModel{
			{ID: "deepseek-ai/DeepSeek-V3.2", Name: "DeepSeek V3.2", Note: "推荐", Recommended: true},
			{ID: "Pro/zai-org/GLM-5.1", Name: "GLM-5.1（Pro）", Note: "编程与 Agent"},
			{ID: "Qwen/Qwen3.6-27B", Name: "Qwen3.6 27B", Note: "通用"},
		},
	},
	{
		ID:      "openai",
		Name:    "OpenAI",
		BaseURL: "https://api.openai.com/v1",
		DocsURL: "https://platform.openai.com/docs/models",
		Note:    "官方模型页在当前网络不可达；候选来自公开目录，请以「检测模型」结果为准。",
		Models: []presetModel{
			{ID: "gpt-6.2-astra-pro", Name: "GPT-6.2 Astra Pro", Note: "旗舰，推荐", Recommended: true},
			{ID: "gpt-6.2-astra", Name: "GPT-6.2 Astra", Note: "均衡"},
			{ID: "gpt-6.2-sol-pro", Name: "GPT-6.2 Sol Pro", Note: "推理"},
		},
	},
}

func findProviderPreset(id string) *providerPreset {
	for i := range providerPresets {
		if providerPresets[i].ID == id {
			return &providerPresets[i]
		}
	}
	return &providerPresets[0]
}
