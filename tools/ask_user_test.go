package tools

import (
	"context"
	"strings"
	"testing"
)

func TestAskUser_Info(t *testing.T) {
	info := NewAskUserTool().Info()

	if info.Name != "AskUser" {
		t.Errorf("expected tool name 'AskUser', got %q", info.Name)
	}
	if info.IsReadOnly {
		t.Error("expected IsReadOnly to be false")
	}
	if len(info.Tags) == 0 {
		t.Error("expected Tags to be defined")
	}
	// 参数必须走 RawSchema：扁平 Parameters 表达不了 array-of-object 的嵌套子字段，
	// 一旦有人加回来，模型就看不到 id/question/options。
	if len(info.Parameters) != 0 {
		t.Errorf("expected no flat Parameters (nested questions require RawSchema), got %d", len(info.Parameters))
	}
	if len(info.RawSchema) == 0 {
		t.Fatal("expected RawSchema to be defined")
	}
}

func TestAskUser_RawSchemaShape(t *testing.T) {
	schema := NewAskUserTool().Info().RawSchema

	required, _ := schema["required"].([]any)
	if len(required) != 1 || required[0] != "questions" {
		t.Fatalf("schema.required = %#v, want [questions]", required)
	}

	props, _ := schema["properties"].(map[string]any)
	questions, _ := props["questions"].(map[string]any)
	if questions["type"] != "array" {
		t.Fatalf("questions.type = %#v, want array", questions["type"])
	}
	if questions["maxItems"] != AskUserQuestionsMax {
		t.Fatalf("questions.maxItems = %#v, want %d", questions["maxItems"], AskUserQuestionsMax)
	}

	items, _ := questions["items"].(map[string]any)
	if items["type"] != "object" {
		t.Fatalf("questions.items.type = %#v, want object", items["type"])
	}
	itemRequired, _ := items["required"].([]any)
	if len(itemRequired) != 3 {
		t.Fatalf("questions.items.required = %#v, want id/question/options", itemRequired)
	}
	itemProps, _ := items["properties"].(map[string]any)
	for _, key := range []string{"id", "question", "options", "multiSelect"} {
		if _, ok := itemProps[key]; !ok {
			t.Errorf("questions.items.properties missing %q", key)
		}
	}
	options, _ := itemProps["options"].(map[string]any)
	optionItems, _ := options["items"].(map[string]any)
	if optionItems["type"] != "string" {
		t.Fatalf("options.items.type = %#v, want string", optionItems["type"])
	}

	// 顶层只声明 questions：question 单题简写是解析器的兼容分支，不进 schema。
	// 声明了 question 却又 required:["questions"]，等于让模型在两套写法之间二选一
	// 而只有一套合法。
	if _, ok := props["question"]; ok {
		t.Error("schema must not declare the legacy question shorthand (contradicts required:[questions])")
	}
	// schema 不得比运行时更严：解析器要求 2 个选项，schema 必须同步为 2。
	if options["minItems"] != AskUserOptionsMin {
		t.Fatalf("options.minItems = %#v, want %d (must match parser)", options["minItems"], AskUserOptionsMin)
	}
}

// TestAskUser_PromptDoesNotRestateSchema 守住"参数说明只写一份"：
// 数量/类型/默认值属 schema，复述到 Prompt 等于同一句话付两遍 Token。
func TestAskUser_PromptDoesNotRestateSchema(t *testing.T) {
	prompt := NewAskUserTool().Info().Prompt
	for _, duplicated := range []string{"maxItems", "minItems", "1–4", "2–4", "默认 false", "字符串数组"} {
		if strings.Contains(prompt, duplicated) {
			t.Errorf("prompt restates schema constraint %q: %s", duplicated, prompt)
		}
	}
}

// TestParseAskUserQuestions_LegacySingle 验证单题简写仍可用。
func TestParseAskUserQuestions_LegacySingle(t *testing.T) {
	qs, err := ParseAskUserQuestions(map[string]any{
		"question":    "用哪个引擎？",
		"options":     []any{"Bbolt", "Pebble"},
		"multiSelect": true,
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(qs) != 1 {
		t.Fatalf("got %d questions, want 1", len(qs))
	}
	if qs[0].ID != "q1" || qs[0].Question != "用哪个引擎？" {
		t.Fatalf("unexpected question: %#v", qs[0])
	}
	if !qs[0].MultiSelect {
		t.Error("multiSelect not propagated")
	}
	if len(qs[0].Options) != 2 {
		t.Fatalf("options = %#v", qs[0].Options)
	}
}

// TestParseAskUserQuestions_Multi 验证一次调用多题。
func TestParseAskUserQuestions_Multi(t *testing.T) {
	qs, err := ParseAskUserQuestions(map[string]any{
		"questions": []any{
			map[string]any{"id": "db", "question": "用哪个存储引擎？", "options": []any{"Bbolt", "Pebble"}},
			map[string]any{"id": "deploy", "question": "部署形态？", "options": []any{"单机", "集群"}},
			map[string]any{"question": "什么时候上线？", "options": []any{"本周", "本月"}}, // 缺 id 自动补
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(qs) != 3 {
		t.Fatalf("got %d questions, want 3", len(qs))
	}
	if qs[0].ID != "db" || qs[1].ID != "deploy" {
		t.Fatalf("ids = %q,%q", qs[0].ID, qs[1].ID)
	}
	if qs[2].ID != "q3" {
		t.Fatalf("missing id should be filled, got %q", qs[2].ID)
	}
	if len(qs[1].Options) != 2 {
		t.Fatalf("options should survive parsing, got %#v", qs[1].Options)
	}
}

// TestParseAskUserQuestions_DuplicateID 验证重复 ID 自动加后缀，答案不会串题。
func TestParseAskUserQuestions_DuplicateID(t *testing.T) {
	qs, err := ParseAskUserQuestions(map[string]any{
		"questions": []any{
			map[string]any{"id": "db", "question": "A", "options": []any{"A1", "A2"}},
			map[string]any{"id": "db", "question": "B", "options": []any{"B1", "B2"}},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if qs[0].ID == qs[1].ID {
		t.Fatalf("duplicate ids not resolved: %q", qs[0].ID)
	}
}

// TestParseAskUserQuestions_ObjectOptions 验证对象选项兼容。
func TestParseAskUserQuestions_ObjectOptions(t *testing.T) {
	qs, err := ParseAskUserQuestions(map[string]any{
		"questions": []any{
			map[string]any{
				"question": "选一个",
				"options": []any{
					map[string]any{"label": "A", "description": "first"},
					map[string]any{"text": "B"},
				},
			},
		},
	})
	if err != nil {
		t.Fatalf("unexpected error: %v", err)
	}
	if len(qs[0].Options) != 2 || qs[0].Options[0] != "A" || qs[0].Options[1] != "B" {
		t.Fatalf("options = %#v", qs[0].Options)
	}
}

// TestParseAskUserQuestions_Empty 是缺陷 1 的回归闸门：
// 没有问题时必须返回错误，不能产出空问题让前端弹空表单。
func TestParseAskUserQuestions_Empty(t *testing.T) {
	cases := []map[string]any{
		nil,
		{},
		{"question": ""},
		{"question": "   "},
		{"questions": []any{}},
		{"questions": []any{map[string]any{"id": "x", "question": "  "}}},
	}
	for i, args := range cases {
		if _, err := ParseAskUserQuestions(args); err == nil {
			t.Errorf("case %d: expected error for empty question", i)
		}
	}
}

// TestParseAskUserQuestions_QuestionsNotArray 模型把 questions 写成单个对象时，
// 错误必须点明「类型不对」，不能落到「没有给出任何要问的问题」——那条错误会让
// 模型以为漏填了内容，下一步照样传对象，白白多烧一轮。
func TestParseAskUserQuestions_QuestionsNotArray(t *testing.T) {
	_, err := ParseAskUserQuestions(map[string]any{
		"questions": map[string]any{"id": "x", "question": "选哪个？"},
	})
	if err == nil {
		t.Fatal("expected error when questions is an object")
	}
	msg := err.Error()
	if !strings.Contains(msg, "数组") {
		t.Fatalf("error should say questions must be an array, got: %s", msg)
	}
	if strings.Contains(msg, "没有给出任何要问的问题") {
		t.Fatalf("error misleads as missing content: %s", msg)
	}
}

// TestParseAskUserQuestions_NoOptions 是"开放式提问"的回归闸门：
// 无选项的题在界面上只是一个空输入框，等于把该由模型想清楚的方案甩回给用户。
// 一律拒绝，并给出"补选项 / 用其他补充"的可执行引导。
func TestParseAskUserQuestions_NoOptions(t *testing.T) {
	cases := []map[string]any{
		{"questions": []any{map[string]any{"id": "x", "question": "什么时候上线？"}}},
		{"questions": []any{map[string]any{"id": "x", "question": "什么时候上线？", "options": []any{}}}},
		{"questions": []any{map[string]any{"id": "x", "question": "选吗？", "options": []any{"只有一个"}}}},
		{"questions": []any{"裸字符串问题"}},
		{"question": "什么时候上线？"},
	}
	for i, args := range cases {
		_, err := ParseAskUserQuestions(args)
		if err == nil {
			t.Errorf("case %d: expected error for question without options", i)
			continue
		}
		msg := err.Error()
		if !strings.Contains(msg, "选项") {
			t.Errorf("case %d: guide should ask for options, got: %s", i, msg)
		}
		if !strings.Contains(msg, "其他补充") {
			t.Errorf("case %d: guide should point to 其他补充 for free-form input, got: %s", i, msg)
		}
	}
}

// TestParseAskUserQuestions_TooMany 验证超出上限是报错而不是静默截断。
func TestParseAskUserQuestions_TooMany(t *testing.T) {
	tooMany := make([]any, 0, AskUserQuestionsMax+1)
	for i := 0; i <= AskUserQuestionsMax; i++ {
		tooMany = append(tooMany, map[string]any{"question": "q", "options": []any{"A", "B"}})
	}
	if _, err := ParseAskUserQuestions(map[string]any{"questions": tooMany}); err == nil {
		t.Error("expected error when questions exceed max")
	}

	tooManyOptions := make([]any, 0, AskUserOptionsMax+1)
	for i := 0; i <= AskUserOptionsMax; i++ {
		tooManyOptions = append(tooManyOptions, string(rune('A'+i)))
	}
	if _, err := ParseAskUserQuestions(map[string]any{
		"question": "选一个",
		"options":  tooManyOptions,
	}); err == nil {
		t.Error("expected error when options exceed max")
	}
}

// TestAskUser_ExecuteMulti 验证工具提示文本覆盖全部问题。
func TestAskUser_ExecuteMulti(t *testing.T) {
	result, err := NewAskUserTool().Execute(ctxWithLogger(), map[string]any{
		"questions": []any{
			map[string]any{"question": "甲问题", "options": []any{"甲1", "甲2"}},
			map[string]any{"question": "乙问题", "options": []any{"乙1", "乙2"}},
		},
	})
	if err != nil {
		t.Fatalf("Execute returned error: %v", err)
	}
	str, _ := result.(string)
	if !strings.Contains(str, "甲问题") || !strings.Contains(str, "乙问题") {
		t.Fatalf("result should mention every question, got: %s", str)
	}
}

// TestAskUser_ExecuteEmpty 验证执行侧同样拒绝空提问。
func TestAskUser_ExecuteEmpty(t *testing.T) {
	if _, err := NewAskUserTool().Execute(ctxWithLogger(), map[string]any{}); err == nil {
		t.Error("expected error for missing questions")
	}
}

func TestAskUser_ExecuteIsNonBlocking(t *testing.T) {
	tool := NewAskUserTool()

	done := make(chan struct{})
	go func() {
		defer close(done)
		tool.Execute(ctxWithLogger(), map[string]any{"question": "test", "options": []any{"是", "否"}})
	}()

	select {
	case <-done:
	case <-context.Background().Done():
		t.Fatal("Execute blocked - expected non-blocking return")
	}
}
