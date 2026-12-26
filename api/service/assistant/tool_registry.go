package assistant

// 本文件是画布助手对七牛声明的工具目录；实际权限由本地工具实现检查。
import "github.com/sunqirui1987/pi-las/api/service/assistant/managedagents"

const (
	getContextTool     = "get_context"
	listOperatorsTool  = "list_operators"
	proposeChangesTool = "propose_changes"
	maxProposalEdits   = 32
)

const canvasSystem = "你是 PI-LAS 工作流画布助手。先读取当前修订和选区，再查询可用算子版本，按需提出最小修改。" +
	"只有 propose_changes 可以生成候选，必须由用户在画布确认应用。不要声称已保存、发布或运行，不要请求样本、私有地址或凭证。"

// conversationRevision 绑定不可变的会话能力；升级前的对话不能续用旧工具配置。
func conversationRevision(connectionRevision string) string {
	return "canvas-native-tools-v1:" + connectionRevision
}

// canvasTools 每次返回新的声明，只注册读取上下文、查询算子和生成候选三种能力。
func canvasTools() []managedagents.Tool {
	return []managedagents.Tool{
		{
			Name:        getContextTool,
			Description: "读取本轮固定的草稿修订、图结构和选区；不返回样本或实际参数值。",
			Properties:  map[string]any{},
		},
		{
			Name:        listOperatorsTool,
			Description: "查询当前账号可用的已发布算子，并读取版本、端口及参数名。可省略筛选。",
			Properties: map[string]any{
				"query":     map[string]any{"type": "string", "maxLength": 100},
				"port_type": map[string]any{"type": "string", "maxLength": 100},
			},
		},
		{
			Name:        proposeChangesTool,
			Description: "基于本轮草稿生成待用户确认的候选，不写草稿、不发布、不运行。",
			Properties: map[string]any{
				"base_revision": map[string]any{"type": "integer", "minimum": 1},
				"operations": map[string]any{
					"type":     "array",
					"minItems": 1,
					"maxItems": maxProposalEdits,
					"items":    editSchema(),
				},
			},
			Required: []string{"base_revision", "operations"},
		},
	}
}

// editSchema 声明每种候选操作的字段，不向模型提供写回或执行入口。
func editSchema() map[string]any {
	text := map[string]any{"type": "string", "minLength": 1}
	value := map[string]any{"type": []string{"string", "boolean", "number", "null"}}
	node := objectSchema(map[string]any{
		"id":          text,
		"operator_id": text,
		"version":     text,
		"parameters":  map[string]any{"type": "object", "additionalProperties": value},
	}, "id", "operator_id", "version")
	return map[string]any{
		"type": "object",
		"oneOf": []map[string]any{
			actionSchema("add_node", map[string]any{"node": node}, "node"),
			actionSchema("remove_node", map[string]any{"id": text}, "id"),
			actionSchema("set_parameter", map[string]any{"id": text, "key": text, "value": value}, "id", "key", "value"),
			actionSchema("connect", map[string]any{"from": text, "to": text}, "from", "to"),
			actionSchema("disconnect", map[string]any{"from": text, "to": text}, "from", "to"),
		},
	}
}

// actionSchema 固定操作名并要求该操作的最小字段集。
func actionSchema(name string, properties map[string]any, required ...string) map[string]any {
	properties["op"] = map[string]any{"type": "string", "enum": []string{name}}
	return objectSchema(properties, append([]string{"op"}, required...)...)
}

// objectSchema 构造关闭额外字段的结构声明，避免引导模型传入资源身份。
func objectSchema(properties map[string]any, required ...string) map[string]any {
	return map[string]any{
		"type":                 "object",
		"properties":           properties,
		"required":             required,
		"additionalProperties": false,
	}
}
