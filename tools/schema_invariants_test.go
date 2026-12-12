package tools

import "testing"

// TestBuiltinToolSchemasHaveArrayItems 是 schema 回归闸门：
// JSON Schema 的 array 必须声明 items，否则模型会自由决定元素形状。
func TestBuiltinToolSchemasHaveArrayItems(t *testing.T) {
	toolList := []FuncTool{
		NewGrepTool(),
		NewRunScriptTool(),
		NewAskUserTool(),
		NewTaskUpdateTool(),
		NewTaskListTool(),
		NewTeamCreateTool(),
		NewCollectResultsTool(nil),
	}
	for _, tool := range toolList {
		info := tool.Info()
		for _, p := range info.Parameters {
			if p.Type != "array" {
				continue
			}
			if p.Items == nil || p.Items.Type == "" {
				t.Errorf("%s.%s: array 参数缺少 items schema", info.Name, p.Name)
			}
		}
		// RawSchema 优先于 Parameters，同一组不变量必须覆盖它：
		// 只查扁平 Parameters 会让改走 RawSchema 的工具（AskUser）空转通过。
		if len(info.RawSchema) > 0 {
			checkRawSchemaArrays(t, info.Name, "$", info.RawSchema)
		}
	}
}

// checkRawSchemaArrays 递归校验 RawSchema：array 必须有 items，object 必须有
// properties 且 required 的键都在 properties 内。
func checkRawSchemaArrays(t *testing.T, toolName, node string, schema map[string]any) {
	t.Helper()

	switch schema["type"] {
	case "array":
		items, ok := schema["items"].(map[string]any)
		if !ok || items["type"] == nil {
			t.Errorf("%s.%s: array 缺少 items schema", toolName, node)
			return
		}
		checkRawSchemaArrays(t, toolName, node+"[]", items)
	case "object":
		props, _ := schema["properties"].(map[string]any)
		if len(props) == 0 {
			t.Errorf("%s.%s: object 缺少 properties", toolName, node)
			return
		}
		for _, req := range requiredKeys(schema["required"]) {
			if _, ok := props[req]; !ok {
				t.Errorf("%s.%s: required %q 不在 properties 中", toolName, node, req)
			}
		}
		for key, raw := range props {
			if child, ok := raw.(map[string]any); ok {
				checkRawSchemaArrays(t, toolName, node+"."+key, child)
			}
		}
	}
}

func requiredKeys(raw any) []string {
	arr, _ := raw.([]any)
	out := make([]string, 0, len(arr))
	for _, item := range arr {
		if s, ok := item.(string); ok {
			out = append(out, s)
		}
	}
	return out
}
