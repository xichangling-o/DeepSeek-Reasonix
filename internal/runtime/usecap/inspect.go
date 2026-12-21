package usecap

import (
	"context"
	"encoding/json"
	"fmt"

	"reasonix/internal/contract/tool"
	"reasonix/internal/ext/plugin"
	"reasonix/internal/runtime/capability"
)

func (t *UseCapabilityTool) inspect(ctx context.Context, id string) (string, error) {
	cat := t.currentCatalog()
	if e, ok := cat.Lookup(id); ok {
		info := map[string]any{
			"id":          e.ID,
			"kind":        e.Kind,
			"name":        e.Name,
			"description": e.Description,
			"status":      e.Status,
			"read_only":   e.ReadOnly,
			"auto_use":    e.AutoUse,
			"requires":    e.Requires,
			"profiles":    e.Profiles,
			"tool_name":   e.ToolName,
			"auto_start":  e.AutoStart,
		}
		if len(e.Aliases) > 0 {
			info["aliases"] = e.Aliases
		}
		// A registry tool answers with its own schema. Without it the model is
		// left guessing argument names for a tool the provider schema hides.
		if e.Kind == capability.KindTool && t.registry != nil {
			if tl, ok := t.registry.Get(e.ToolName); ok {
				info["input_schema"] = json.RawMessage(tl.Schema())
			}
		}
		b, _ := json.MarshalIndent(info, "", "  ")
		// For MCP entries, list tools without side effects: live tools when the
		// server is connected, cached schema otherwise. Inspect runs before
		// permission and hook gates, so it never starts a subprocess or connects.
		if e.Kind == capability.KindMCPServer || e.Kind == capability.KindMCPTool {
			server := e.Source
			if server == "" {
				server = e.ConnectName
			}
			toolFilter := ""
			if e.Kind == capability.KindMCPTool {
				parsedServer, raw, err := parseMCPCapabilityID(e.ID)
				if err != nil {
					return string(b), nil
				}
				if server == "" {
					server = parsedServer
				} else if parsedServer != server {
					return string(b), nil
				}
				toolFilter = raw
			}
			if server != "" {
				if !t.serverEnabled(server) {
					return string(b) + "\n\nServer is disabled in this session.", nil
				}
				if t.host != nil && t.host.HasClient(server) {
					// serverTools refreshes the snapshot too: inspecting a
					// server another tab connected restores tool routing here.
					tools, err := t.serverTools(ctx, server)
					if err != nil {
						return string(b) + "\n\nTool listing failed: " + err.Error(), nil
					}
					return string(b) + "\n\nTools:\n" + inspectToolListJSON(server, filterInspectTools(tools, toolFilter)), nil
				}
				if spec, ok := t.specFor(server); ok {
					if cs, ok := plugin.LoadCachedSchemaForSpec(spec); ok && len(cs.Tools) > 0 {
						var list []inspectToolInfo
						for _, ct := range cs.Tools {
							if toolFilter != "" && ct.Name != toolFilter {
								continue
							}
							list = append(list, inspectToolInfo{
								ID:          "mcp-tool:" + server + "/" + ct.Name,
								Name:        plugin.ModelToolName(server, ct.Name),
								Description: ct.Description,
								ReadOnly:    ct.ReadOnly,
								Schema:      ct.Schema,
							})
						}
						extra, _ := json.MarshalIndent(list, "", "  ")
						return string(b) + "\n\nTools (from cached schema; server not started):\n" + string(extra), nil
					}
					return string(b) + "\n\nServer not connected and no cached tool schema; call use_capability(action=\"call\", capability_id=\"mcp-server:" + server + "\") to connect (after approval) and list its tools.", nil
				}
			}
		}
		return string(b), nil
	}
	return "", fmt.Errorf("unknown capability_id %q", id)
}

// schemaFor returns only what is needed to call one capability: its identity,
// description and input JSON schema. It is the on-demand schema-loading path
// that lets the model discover a hidden or MCP tool without loading the whole
// catalog entry, and it never starts a server subprocess.
func (t *UseCapabilityTool) schemaFor(ctx context.Context, id string) (string, error) {
	cat := t.currentCatalog()
	e, ok := cat.Lookup(id)
	if !ok {
		return "", fmt.Errorf("unknown capability_id %q", id)
	}
	info := map[string]any{
		"id": e.ID, "kind": e.Kind, "name": e.Name, "description": e.Description, "read_only": e.ReadOnly,
	}
	switch e.Kind {
	case capability.KindTool:
		if t.registry != nil {
			if tl, ok := t.registry.Get(e.ToolName); ok {
				info["input_schema"] = json.RawMessage(tl.Schema())
			}
		}
	case capability.KindMCPTool:
		server := e.Source
		if server == "" {
			server = e.ConnectName
		}
		raw := ""
		if parsedServer, parsedRaw, err := parseMCPCapabilityID(e.ID); err == nil {
			raw = parsedRaw
			if server == "" {
				server = parsedServer
			}
		}
		if server == "" || raw == "" {
			return "", fmt.Errorf("capability %q does not name an MCP tool", id)
		}
		if spec, ok := t.specFor(server); ok {
			if cs, ok := plugin.LoadCachedSchemaForSpec(spec); ok {
				for _, ct := range cs.Tools {
					if ct.Name == raw && len(ct.Schema) > 0 {
						info["input_schema"] = ct.Schema
						break
					}
				}
			}
		}
		if _, found := info["input_schema"]; !found && t.host != nil && t.host.HasClient(server) {
			if tools, err := t.serverTools(ctx, server); err == nil {
				for _, tl := range filterInspectTools(tools, raw) {
					info["input_schema"] = json.RawMessage(tl.Schema())
					break
				}
			}
		}
		if _, found := info["input_schema"]; !found {
			info["note"] = "schema not cached yet; connect the server with use_capability(action=\"call\", capability_id=\"mcp-server:" + server + "\") or inspect it after it connects"
		}
	case capability.KindSkill:
		info["note"] = "skills are invoked with {name, arguments} through run_skill/read_skill; inspect this id for the skill's description"
	}
	b, _ := json.MarshalIndent(info, "", "  ")
	return string(b), nil
}

// filterInspectTools narrows concrete mcp-tool inspection to that exact tool.
// Server inspection intentionally keeps the full directory. This prevents a
// restricted sub-agent allowed one tool from discovering sibling tool schemas
// through action=inspect on its allowed capability ID.
func filterInspectTools(tools []tool.Tool, raw string) []tool.Tool {
	if raw == "" {
		return tools
	}
	filtered := make([]tool.Tool, 0, 1)
	for _, tl := range tools {
		if m, ok := tl.(tool.MCPMetadata); ok && m.MCPRawToolName() == raw {
			filtered = append(filtered, tl)
			break
		}
	}
	return filtered
}

type inspectToolInfo struct {
	ID          string          `json:"id"`
	Name        string          `json:"name"`
	Description string          `json:"description"`
	ReadOnly    bool            `json:"read_only"`
	Schema      json.RawMessage `json:"input_schema,omitempty"`
}

// inspectToolListJSON renders a server's live tools as the capability-id
// directory shared by inspect and the first-discovery connect result.
func inspectToolListJSON(server string, tools []tool.Tool) string {
	var list []inspectToolInfo
	for _, tl := range tools {
		raw := ""
		if m, ok := tl.(tool.MCPMetadata); ok {
			raw = m.MCPRawToolName()
		}
		list = append(list, inspectToolInfo{
			ID:          "mcp-tool:" + server + "/" + raw,
			Name:        tl.Name(),
			Description: tl.Description(),
			ReadOnly:    tl.ReadOnly(),
			Schema:      tl.Schema(),
		})
	}
	extra, _ := json.MarshalIndent(list, "", "  ")
	return string(extra)
}

// catalogRead resolves the host-side catalog reads (search, list, inspect,
// schema) without executing anything. Inspect and schema require a capability
// id; search and list do not.
func (t *UseCapabilityTool) catalogRead(ctx context.Context, action, id, query string, limit int, args json.RawMessage) (string, error) {
	switch action {
	case ActionSearch:
		return t.searchCapabilities(query, limit)
	case ActionList:
		return t.listCapabilities()
	case ActionInspect:
		if id == "" {
			return "", fmt.Errorf("capability_id is required for action=inspect%s", misplacedArgumentHint(args, "capability_id"))
		}
		return t.inspect(ctx, id)
	case ActionSchema:
		if id == "" {
			return "", fmt.Errorf("capability_id is required for action=schema%s", misplacedArgumentHint(args, "capability_id"))
		}
		return t.schemaFor(ctx, id)
	default:
		return "", fmt.Errorf("unknown catalog action %q", action)
	}
}
