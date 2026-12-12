package agents

import (
	"encoding/json"
	"time"

	gochatcore "github.com/DotNetAge/gochat/core"
	"github.com/DotNetAge/goharness/events"
	"github.com/DotNetAge/goharness/hooks"
	"github.com/DotNetAge/goharness/tools"
)

// parseToolInvocations 将 LLM 工具调用对象转换为内部 hook 格式。
//
// 过滤掉无效调用（缺少 ID 或名称）。参数解析规则：
//   - 合法 JSON：反序列化为 map[string]any
//   - 非法 JSON：保存为 {"raw_args": original_string} 以保留原始数据
func parseToolInvocations(calls []gochatcore.ToolCall) []hooks.ToolCallInvocation {
	if len(calls) == 0 {
		return nil
	}
	invocs := make([]hooks.ToolCallInvocation, 0, len(calls))
	for _, tc := range calls {
		if tc.ID == "" || tc.Name == "" {
			continue
		}
		var params map[string]any
		if tc.Arguments != "" {
			if err := json.Unmarshal([]byte(tc.Arguments), &params); err != nil {
				params = map[string]any{"raw_args": tc.Arguments}
			}
		}
		invocs = append(invocs, hooks.ToolCallInvocation{
			ID:        tc.ID,
			Name:      tc.Name,
			Arguments: params,
		})
	}
	return invocs
}

// failedToolResult 为工具执行错误或中止创建一个失败的 ToolResult。
//
// 参数：
//   - toolName: 失败的工具名称
//   - toolCallID: 来自 LLM 响应的工具调用 ID
//   - errMsg: 人类可读的错误信息
//   - start: 执行开始时间戳（用于计算耗时）
func failedToolResult(toolName, toolCallID, errMsg string, start time.Time) hooks.ToolResult {
	return hooks.ToolResult{
		ToolName:   toolName,
		ToolCallID: toolCallID,
		Success:    false,
		Error:      errMsg,
		Duration:   time.Since(start),
	}
}

// buildToolResult 根据工具执行输出或错误构造 ToolResult。
//
// 参数：
//   - inv: 原始工具调用（名称、ID、参数）
//   - execResult: ToolExecutor 的执行结果（出错时可能为 nil）
//   - execErr: 工具执行错误（成功时为 nil）
//   - start: 开始时间戳（用于计算耗时）
func buildToolResult(inv hooks.ToolCallInvocation, execResult *tools.ToolExecutionResult, execErr error, start time.Time) hooks.ToolResult {
	tr := hooks.ToolResult{
		ToolName:   inv.Name,
		ToolCallID: inv.ID,
		Duration:   time.Since(start),
	}
	if execErr != nil {
		tr.Error = execErr.Error()
		tr.Success = false
	} else if execResult != nil {
		tr.Result = execResult.Result
		tr.Metadata = execResult.Metadata
		// 透传工具返回的图片数据，供 ToolHook.After（ImageHook）提取后
		// 以 image_url 消息的形式进入上下文。
		tr.Images = execResult.Images
		tr.Duration = execResult.Duration
		tr.Success = execResult.Error == nil
		if execResult.Error != nil {
			tr.Error = execResult.Error.Error()
		}
	}
	return tr
}

// eventResultMeta 将工具结果携带的旁路统计转换为 ToolExecEnd 事件的
// result_meta 字段（map[string]any）；Metadata 为空或类型不符时返回 nil。
func eventResultMeta(metadata any) map[string]any {
	if m, ok := metadata.(map[string]any); ok {
		return m
	}
	return nil
}

// summarizeAskQuestions 生成挂起提问的一行摘要（落盘 / 日志 / 前端提示用）。
// 单题直接用题干；多题用分号连接，保证排障时能一眼看出问了什么。
func summarizeAskQuestions(qs []events.AskUserQuestion) string {
	if len(qs) == 0 {
		return ""
	}
	out := qs[0].Question
	for _, q := range qs[1:] {
		out += "；" + q.Question
	}
	return out
}

// buildParamSchema 将 Parameter 切片转换为 LLM 工具定义所需的 JSON Schema 格式。
//
// 生成标准 JSON Schema 的 "object" 类型，每个参数对应一个 property。
func buildParamSchema(params []tools.Parameter) json.RawMessage {
	if len(params) == 0 {
		return json.RawMessage(`{"type":"object","properties":{}}`)
	}
	schema := map[string]any{
		"type":       "object",
		"properties": map[string]any{},
	}
	props := schema["properties"].(map[string]any)
	var required []string
	for _, p := range params {
		if p.Required {
			required = append(required, p.Name)
		}
		prop := map[string]any{
			"type":        paramTypeToJSONType(p.Type),
			"description": p.Description,
		}
		if len(p.Enum) > 0 {
			prop["enum"] = p.Enum
		}
		if p.Items != nil && paramTypeToJSONType(p.Type) == "array" {
			item := map[string]any{"type": paramTypeToJSONType(p.Items.Type)}
			if p.Items.Description != "" {
				item["description"] = p.Items.Description
			}
			if len(p.Items.Enum) > 0 {
				item["enum"] = p.Items.Enum
			}
			prop["items"] = item
		}
		props[p.Name] = prop
	}
	if len(required) > 0 {
		schema["required"] = required
	}
	b, err := json.Marshal(schema)
	if err != nil {
		return json.RawMessage(`{"type":"object","properties":{}}`)
	}
	return b
}

// paramTypeToJSONType 将 Go/工具参数类型字符串映射为 JSON Schema 类型名。
//
// 映射规则：
//   - "integer", "int", "int64", "int32" → "integer"
//   - "number", "float64", "float32" → "number"
//   - "boolean", "bool" → "boolean"
//   - "array", "[]string", "[]int" → "array"
//   - "object", "map" → "object"
//   - 其他 → "string"（默认值）
func paramTypeToJSONType(t string) string {
	switch t {
	case "integer", "int", "int64", "int32":
		return "integer"
	case "number", "float64", "float32":
		return "number"
	case "boolean", "bool":
		return "boolean"
	case "array", "[]string", "[]int":
		return "array"
	case "object", "map":
		return "object"
	default:
		return "string"
	}
}
