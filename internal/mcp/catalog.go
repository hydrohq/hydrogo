package mcp

// ToolSummary describes an MCP tool exposed by HydroGo for operator
// inspection in Admin Studio without coupling UI routes to JSON-RPC internals.
type ToolSummary struct {
	Name        string `json:"name"`
	Description string `json:"description"`
	Category    string `json:"category"`
	Mutating    bool   `json:"mutating"`
}

// CatalogSummary returns the active MCP tools surfaced on this instance.
func CatalogSummary(workflowsEnabled bool) []ToolSummary {
	tools := []ToolSummary{
		{
			Name:        "define_content_type",
			Description: "Define or update a dynamic YAML content type and provision its database table",
			Category:    "schema",
			Mutating:    true,
		},
		{
			Name:        "query_collection",
			Description: "Query collection records with filtering, sorting, pagination, and search",
			Category:    "content",
			Mutating:    false,
		},
		{
			Name:        "mutate_record",
			Description: "Create, update, or delete records in dynamic collections with tamper-evident auditing",
			Category:    "content",
			Mutating:    true,
		},
		{
			Name:        "system_info",
			Description: "Inspect HydroGo runtime status, content types, active tenant, and security configuration",
			Category:    "system",
			Mutating:    false,
		},
		{
			Name:        "system_verify_audit",
			Description: "Verify cryptographic SHA-256 chain integrity across audit logs",
			Category:    "system",
			Mutating:    false,
		},
	}
	if workflowsEnabled {
		tools = append(tools,
			ToolSummary{
				Name:        "workflow_list",
				Description: "List loaded declarative YAML durable workflows and step summaries",
				Category:    "workflows",
				Mutating:    false,
			},
			ToolSummary{
				Name:        "workflow_runs",
				Description: "Inspect durable workflow execution runs filtered by workflow_id or status",
				Category:    "workflows",
				Mutating:    false,
			},
		)
	}
	return tools
}
