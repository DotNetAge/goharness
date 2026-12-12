package tools

import (
	"fmt"
	"strings"

	"github.com/DotNetAge/goharness/events"
)

// AskUserQuestionsMax 是单次 AskUser 调用允许的最大问题数。
// 与 schema 的 maxItems 必须一致：数字只在一处定义，避免提示词与校验各说一套。
const AskUserQuestionsMax = 4

// AskUserOptionsMax 是单题允许的最大选项数。
const AskUserOptionsMax = 4

// AskUserOptionsMin 是单题最少选项数。
//
// 不允许开放式提问：AskUser 的每一题都必须让用户有东西可点。没有选项的题在界面上
// 只剩一个空输入框，等于让模型把「该由它想清楚的方案」原样甩回给用户；用户要自由
// 表述时，界面每条带选项的题下方自带「其他补充」输入。
const AskUserOptionsMin = 2

// ParseAskUserQuestions 归一化 AskUser 参数为问题列表。
//
// 这是唯一解析入口：工具执行、挂起适配、宿主补全都调它，避免多点解析各丢一部分
// （历史上 options 曾因适配层与宿主侧各解析一半而静默丢失）。
//
// 支持两种写法：
//   - questions: [{id, question, options, multiSelect}]（主写法）
//   - question + options + multiSelect（单题简写，等价于只有一个元素）
//
// 返回的每个问题都带非空 ID：模型没给时按序号补，重复 ID 自动加后缀，
// 保证答案能按 ID 对齐回对应提问。
func ParseAskUserQuestions(args map[string]any) ([]events.AskUserQuestion, error) {
	if args == nil {
		return nil, fmt.Errorf("%s", askUserMissingGuide())
	}

	questions, err := parseAskUserQuestionsArray(args["questions"])
	if err != nil {
		return nil, err
	}
	if len(questions) > 0 {
		return questions, nil
	}

	question := strings.TrimSpace(stringArg(args["question"]))
	if question == "" {
		return nil, fmt.Errorf("%s", askUserMissingGuide())
	}
	options, err := parseAskUserOptions(args["options"])
	if err != nil {
		return nil, err
	}
	if len(options) < AskUserOptionsMin {
		return nil, askUserOptionsGuide(1, question)
	}
	return []events.AskUserQuestion{{
		ID:          "q1",
		Question:    question,
		Options:     options,
		MultiSelect: askUserMultiSelect(args),
	}}, nil
}

// askUserOptionsGuide 是"某题没有选项"时的柔性引导。
// 与空 question 同理：不能放行成空表单，也不能只回一句裸错误——模型要知道
// 下一步该往哪个方向补齐，否则会把同样的题再问一遍。
func askUserOptionsGuide(idx int, question string) error {
	return fmt.Errorf("%s", BuildGuide(
		fmt.Sprintf("调用 AskUser 时第 %d 个问题没有可选项：%s", idx, question),
		fmt.Sprintf("AskUser 不允许开放式提问；少于 %d 个选项的题，用户界面只剩一个空输入框", AskUserOptionsMin),
		fmt.Sprintf("给该题补上 %d–%d 个具体选项后重新调用；需要用户补充自有答案时不用留开放式题，界面选项下方自带「其他补充」", AskUserOptionsMin, AskUserOptionsMax),
	))
}

// parseAskUserQuestionsArray 解析 questions 数组；未提供时返回 nil（交给单题简写）。
func parseAskUserQuestionsArray(raw any) ([]events.AskUserQuestion, error) {
	if raw == nil {
		return nil, nil
	}
	arr, ok := raw.([]any)
	if !ok {
		// 模型常见错误：把 questions 写成单个对象。必须点明是「类型不对」，
		// 否则会落到「没有给出任何要问的问题」，模型拿这条错误再犯一次同样的错。
		return nil, fmt.Errorf("%s", BuildGuide(
			"调用 AskUser 时 questions 不是数组",
			"questions 必须是问题对象组成的数组，单个对象无法呈现给用户",
			"改写为 {\"questions\":[{\"id\":\"...\",\"question\":\"...\"}]} 后重新调用",
		))
	}
	if len(arr) == 0 {
		return nil, nil
	}
	if len(arr) > AskUserQuestionsMax {
		return nil, fmt.Errorf("%s", BuildGuide(
			fmt.Sprintf("调用 AskUser 时一次给了 %d 个问题", len(arr)),
			fmt.Sprintf("单次提问最多 %d 个问题，超出部分无法呈现给用户", AskUserQuestionsMax),
			fmt.Sprintf("把问题压缩到 %d 个以内后重新调用", AskUserQuestionsMax),
		))
	}

	seen := make(map[string]int, len(arr))
	out := make([]events.AskUserQuestion, 0, len(arr))
	for i, item := range arr {
		var q events.AskUserQuestion
		switch v := item.(type) {
		case string:
			q.Question = strings.TrimSpace(v)
		case map[string]any:
			q.ID = strings.TrimSpace(stringArg(v["id"]))
			q.Question = strings.TrimSpace(stringArg(v["question"]))
			options, err := parseAskUserOptions(v["options"])
			if err != nil {
				return nil, err
			}
			q.Options = options
			q.MultiSelect = askUserMultiSelect(v)
		default:
			return nil, fmt.Errorf("%s", BuildGuide(
				fmt.Sprintf("调用 AskUser 时第 %d 个问题的格式无法识别", i+1),
				"每个问题必须是对象（id + question），不是裸值",
				"把该题改写为 {\"id\": \"...\", \"question\": \"...\"} 后重新调用",
			))
		}
		if q.Question == "" {
			return nil, fmt.Errorf("%s", BuildGuide(
				fmt.Sprintf("调用 AskUser 时第 %d 个问题没有正文", i+1),
				"question 为空会让用户拿到一个没有内容的空表单",
				"给每个问题补上一句话的 question 后重新调用",
			))
		}
		// 字符串写法（裸问题）永远没有选项，必然落到这里；对象写法漏传 options 同理。
		if len(q.Options) < AskUserOptionsMin {
			return nil, askUserOptionsGuide(i+1, q.Question)
		}
		if q.ID == "" {
			q.ID = fmt.Sprintf("q%d", i+1)
		}
		if n := seen[q.ID]; n > 0 {
			seen[q.ID] = n + 1
			q.ID = fmt.Sprintf("%s-%d", q.ID, n+1)
		}
		seen[q.ID] = 1
		out = append(out, q)
	}
	return out, nil
}

// parseAskUserOptions 归一化单题选项：字符串与 {label,description} 对象都认，
// 去空去重；超过上限时返回错误而不是静默截断（截断等于替模型做决定）。
func parseAskUserOptions(raw any) ([]string, error) {
	arr, ok := raw.([]any)
	if !ok || len(arr) == 0 {
		return nil, nil
	}
	out := make([]string, 0, len(arr))
	seen := make(map[string]bool, len(arr))
	for _, item := range arr {
		label := askUserOptionLabel(item)
		if label == "" || seen[label] {
			continue
		}
		seen[label] = true
		out = append(out, label)
	}
	if len(out) > AskUserOptionsMax {
		return nil, fmt.Errorf("%s", BuildGuide(
			fmt.Sprintf("调用 AskUser 时某题给了 %d 个选项", len(out)),
			fmt.Sprintf("单题选项最多 %d 个，超出部分会被用户当成噪声跳过", AskUserOptionsMax),
			fmt.Sprintf("把选项压到 %d 个以内（该题至少要 %d 个）；选项太碎时合并同类项，不要改成开放式问题", AskUserOptionsMax, AskUserOptionsMin),
		))
	}
	return out, nil
}

// askUserOptionLabel 把单个选项归一化为展示文案。
// schema 声明元素为字符串，但模型仍会传 {label, description} 对象，这里兼容，
// 避免把已经给出的选项静默丢弃。
func askUserOptionLabel(o any) string {
	switch v := o.(type) {
	case string:
		return strings.TrimSpace(v)
	case map[string]any:
		for _, key := range []string{"label", "text", "value", "name"} {
			if s, ok := v[key].(string); ok {
				if label := strings.TrimSpace(s); label != "" {
					return label
				}
			}
		}
	}
	return ""
}

// askUserMultiSelect 读取多选题标记，兼容 camelCase 与 snake_case。
func askUserMultiSelect(args map[string]any) bool {
	if v, ok := args["multiSelect"].(bool); ok {
		return v
	}
	if v, ok := args["multi_select"].(bool); ok {
		return v
	}
	return false
}

// stringArg 读取字符串参数；非字符串或空白返回空串。
func stringArg(raw any) string {
	s, _ := raw.(string)
	return s
}

// askUserMissingGuide 是"一个问题都没有"时的柔性引导。
func askUserMissingGuide() string {
	return BuildGuide(
		"调用 AskUser 时没有给出任何要问的问题",
		"questions 为空，无法向用户提问",
		"把 1–4 个问题放进 questions 数组（每项含 id 与 question）；单个问题也可用 question 字段",
	)
}

// askUserQuestionsSchema 是 AskUser 的完整参数 schema。
//
// 必须走 ToolInfo.RawSchema：ParameterItems 只支持 {type, description, enum}，
// 表达不了 array-of-object 的嵌套子字段，扁平成 items:{type:"object"} 后模型
// 看不到 id/question/options，"参数说明"就失效了。
//
// 机械约束（数量、类型、必填、默认）只写在这里，不再在 Prompt 里复述——
// 工具定义的 Description 是每次请求的固定前缀，重复一遍就是双份 Token。
//
// 约束口径：schema 不得比运行时更严，也不得更松——严了模型规避合法调用，
// 松了模型按 schema 传却被打回，两种都是漂移。question 单题简写只作为旧
// transcript / 旧宿主的兼容分支存在于解析器里，不进 schema，避免与
// required:["questions"] 自相矛盾。
func askUserQuestionsSchema() map[string]any {
	return map[string]any{
		"type":     "object",
		"required": []any{"questions"},
		"properties": map[string]any{
			"questions": map[string]any{
				"type":        "array",
				"minItems":    1,
				"maxItems":    AskUserQuestionsMax,
				"description": "要问的问题列表，用户在同一张表单里整组提交。",
				"items": map[string]any{
					"type":     "object",
					"required": []any{"id", "question", "options"},
					"properties": map[string]any{
						"id": map[string]any{
							"type":        "string",
							"description": "短标识，小写字母或下划线，如 db、deploy。本次调用内唯一，答案按它回传。",
						},
						"question": map[string]any{
							"type":        "string",
							"description": "一句话问题，只写问题本身；一题只问一件事。",
						},
						"options": map[string]any{
							"type":        "array",
							"minItems":    AskUserOptionsMin,
							"maxItems":    AskUserOptionsMax,
							"description": "必填：该题的具体选项标签。推荐项在标签末尾标“（推荐）”，理由写进 question；用户要自由表述时由界面「其他补充」收集，不要留无选项的题。",
							"items":       map[string]any{"type": "string"},
						},
						"multiSelect": map[string]any{
							"type":        "boolean",
							"description": "true 表示该题可多选；默认 false 单选。",
						},
					},
				},
			},
		},
	}
}
