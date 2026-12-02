package mcp

import (
	"strings"

	"mcode/internal/designsystem"
)

const designSystemToolName = "design_system"

func (r *Registry) registerDesignSystemTools(s *Server) {
	r.Register(ToolDefinition{
		Name:        designSystemToolName,
		Description: "项目没有设计 token 时，按产品类型生成配色、风格、字体与避免做法的精简设计规范。",
		InputSchema: map[string]any{
			"type": "object",
			"properties": map[string]any{
				"query": map[string]any{
					"type":        "string",
					"description": "英文产品类型加 2 到 4 个特征词，例如 \"SaaS dashboard analytics\"、\"beauty spa booking\"。",
				},
				"mode": map[string]any{
					"type":        "string",
					"enum":        []string{"auto", "light", "dark"},
					"description": "明暗模式，默认 auto：由产品类型、需求里的 dark mode 等词和风格自动决定。",
				},
			},
			"required": []string{"query"},
		},
		IsWrite: false,
		Handler: handleDesignSystem,
	})
}

func handleDesignSystem(_ ToolContext, args map[string]any) ToolResult {
	query, _ := args["query"].(string)
	query = strings.TrimSpace(query)
	if query == "" {
		return toolError(CodeInvalidArguments, "Missing required argument: 'query'.", false)
	}
	mode, _ := args["mode"].(string)
	switch mode {
	case "", "auto", "light", "dark":
	default:
		return toolError(CodeInvalidArguments, "Argument 'mode' must be one of: auto, light, dark.", false)
	}
	res, err := designsystem.Generate(query, mode)
	if err != nil {
		return toolError(CodeNotFound, err.Error(), false)
	}
	return toolSuccess(res.Markdown())
}
