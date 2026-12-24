package registry

import "strings"

// codexLiveThinkingLevels are the reasoning efforts the thinking pipeline
// accepts for Codex. Client-only modes such as "ultra" (automatic delegation)
// and "persistent" are dropped, matching the static Codex catalog.
var codexLiveThinkingLevels = map[string]struct{}{
	"none": {}, "minimal": {}, "low": {}, "medium": {}, "high": {}, "xhigh": {}, "max": {},
}

// CodexModelInfoFromClientEntry converts a Codex client model template, as
// returned by the upstream Codex models API, into a routable model definition.
// It returns nil for entries that are hidden or not usable through the API.
func CodexModelInfoFromClientEntry(entry map[string]any) *ModelInfo {
	slug, _ := entry["slug"].(string)
	slug = strings.TrimSpace(slug)
	if slug == "" {
		return nil
	}
	if visibility, _ := entry["visibility"].(string); visibility != "list" {
		return nil
	}
	if supported, ok := entry["supported_in_api"].(bool); ok && !supported {
		return nil
	}

	info := &ModelInfo{
		ID:                        slug,
		Object:                    "model",
		OwnedBy:                   "openai",
		Type:                      "openai",
		SupportedParameters:       []string{"tools"},
		SupportedOutputModalities: []string{"text"},
	}
	info.DisplayName, _ = entry["display_name"].(string)
	info.Description, _ = entry["description"].(string)
	if contextWindow, ok := entry["context_window"].(float64); ok && contextWindow > 0 {
		info.ContextLength = int(contextWindow)
	}
	if updates, ok := entry["supports_reasoning_effort_updates"].(bool); ok {
		info.SupportConfigurationUpdate = updates
	}
	if searchType, _ := entry["web_search_tool_type"].(string); searchType != "" {
		webSearch := true
		info.NativeCapabilities = &NativeCapabilities{WebSearch: &webSearch}
	}
	if modalities, ok := entry["input_modalities"].([]any); ok {
		for _, raw := range modalities {
			if modality, _ := raw.(string); modality == "text" || modality == "image" {
				info.SupportedInputModalities = append(info.SupportedInputModalities, modality)
			}
		}
	}
	if levels, ok := entry["supported_reasoning_levels"].([]any); ok {
		var accepted []string
		for _, raw := range levels {
			level, _ := raw.(map[string]any)
			effort, _ := level["effort"].(string)
			if _, known := codexLiveThinkingLevels[effort]; known {
				accepted = append(accepted, effort)
			}
		}
		if len(accepted) > 0 {
			info.Thinking = &ThinkingSupport{Levels: accepted}
		}
	}
	return info
}
