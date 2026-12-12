package tools

import (
	"context"
	"fmt"
	"strings"

	"github.com/DotNetAge/goharness/events"
)

// AskUser 实现了非阻塞用户交互工具。
// 与旧设计的区别：
//   - 非阻塞设计：工具直接返回，不等待用户输入
//   - SecurityLevel 为 LevelSafe，不触发权限检查
//   - 思考循环在工具执行后被 runtime 检测并暂停
//   - 用户的回答作为普通用户消息发送给 LLM
//
// 一次调用可以提 1–4 个问题：所有问题在同一张表单里呈现，用户整组一次性提交，
// 答案按问题 ID 返回。一次调用 = 一个挂起 = 一条工具结果，协议上天然是配对完整的。
//
// 交互流程：
//  1. LLM 调用 AskUser 工具并传入问题列表
//  2. 工具直接返回提示消息
//  3. Runtime 检测到 AskUser 调用，发射 AskUserPending 事件
//  4. 思考循环暂停
//  5. 前端显示表单（多题同屏）
//  6. 用户整组提交后通过普通消息发送
//  7. LLM 从新对话周期继续推理
type AskUser struct {
	info *ToolInfo
}

// NewAskUserTool 创建一个 AskUser 工具实例。
//
// 返回：
//   - FuncTool: 配置好的 AskUser 工具实例
func NewAskUserTool() FuncTool {
	return &AskUser{
		info: &ToolInfo{
			Name:        "AskUser",
			Description: "向用户提问以收集信息或获取决策。一次调用可提多个问题，整组提交后按 id 返回答案。",
			// Prompt 只写 schema 表达不了的行为纪律：数量、类型、必填、默认值
			// 全部由 RawSchema 的字段说明承载，此处复述等于同一句话付两遍 Token。
			Prompt: `向用户提问以收集信息或获取决策。一次调用可提多个问题；
只问真正缺失、且无法从上下文或工具结果推断的信息。能查证的不问。
不允许开放式提问：每题都要给出可点的选项，需要用户自由表述时由选项下方的「其他补充」承接。
不要索取密码、密钥、证件号等凭据。`,
			Tags:          []string{"interaction", "question", "clarify", "human"},
			IsReadOnly:    false,
			SecurityLevel: events.LevelSafe,
			// 嵌套 questions 必须用 RawSchema（见 askUserQuestionsSchema）。
			RawSchema: askUserQuestionsSchema(),
		},
	}
}

// Info 返回 AskUser 工具的元信息。
func (t *AskUser) Info() *ToolInfo {
	return t.info
}

// Execute 执行非阻塞用户提问操作。
// 直接返回提示消息，告诉 LLM 问题已提出，等待用户响应。
// Runtime 会检测 AskUser 调用并暂停思考循环；真实执行路径见
// toolExecutorAdapter.Execute 的 AskUser 特殊路由。
//
// 参数：
//   - ctx: 上下文
//   - params: questions 数组，或 question / options / multiSelect 单题简写
//
// 返回：
//   - string: 提示消息
//   - error: 参数不合格时返回可执行的引导（不是裸错误）
func (t *AskUser) Execute(ctx context.Context, params map[string]any) (any, error) {
	questions, err := ParseAskUserQuestions(params)
	if err != nil {
		return nil, err
	}

	if len(questions) == 1 {
		return fmt.Sprintf(`已向用户提问："%s"。等待他们的回复...`, questions[0].Question), nil
	}

	lines := make([]string, 0, len(questions))
	for i, q := range questions {
		lines = append(lines, fmt.Sprintf("%d. %s", i+1, q.Question))
	}
	return fmt.Sprintf("已向用户提出 %d 个问题：\n%s\n等待整组回答...", len(questions), strings.Join(lines, "\n")), nil
}
