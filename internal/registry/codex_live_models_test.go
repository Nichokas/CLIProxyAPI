package registry

import (
	"strings"
	"testing"

	"github.com/MoeForge/moego/json"
)

func codexLiveTestEntry(slug, description string) map[string]any {
	return map[string]any{
		"slug": slug, "display_name": slug, "description": description, "base_instructions": "b",
		"minimal_client_version": "0.177.0", "visibility": "list", "priority": float64(1),
		"context_window": float64(272000), "max_context_window": float64(872000),
		"default_reasoning_level":    "low",
		"supported_reasoning_levels": []any{map[string]any{"effort": "low"}},
	}
}

func codexClientCatalogDescription(t *testing.T, slug string) (string, bool) {
	t.Helper()
	var payload codexClientModelsPayload
	if err := json.Unmarshal(GetCodexClientModelsJSON(), &payload); err != nil {
		t.Fatalf("decode catalog: %v", err)
	}
	for _, model := range payload.Models {
		if model["slug"] == slug {
			description, _ := model["description"].(string)
			return description, true
		}
	}
	return "", false
}

func TestMergeCodexClientLiveModels(t *testing.T) {
	codexClientCatalogStore.mu.Lock()
	savedBase, savedLive := codexClientCatalogStore.base, codexClientCatalogStore.live
	codexClientCatalogStore.mu.Unlock()
	t.Cleanup(func() {
		codexClientCatalogStore.mu.Lock()
		codexClientCatalogStore.base, codexClientCatalogStore.live = savedBase, savedLive
		_, _ = codexClientCatalogStore.publishLocked()
		codexClientCatalogStore.mu.Unlock()
	})

	revision := GetCodexClientModelsRevision()
	baseDescription, ok := codexClientCatalogDescription(t, "gpt-5.5")
	if !ok {
		t.Fatal("embedded catalog lacks gpt-5.5")
	}

	invalid := codexLiveTestEntry("gpt-live-invalid", "x")
	delete(invalid, "base_instructions")
	accepted := MergeCodexClientLiveModels([]map[string]any{
		codexLiveTestEntry("gpt-live-new", "from upstream"),
		codexLiveTestEntry("gpt-5.5", "upstream copy"),
		invalid,
	})
	if len(accepted) != 2 {
		t.Fatalf("accepted %d entries, want 2 (invalid skipped)", len(accepted))
	}
	if GetCodexClientModelsRevision() == revision {
		t.Fatal("merging a new slug did not change the catalog")
	}
	if description, ok := codexClientCatalogDescription(t, "gpt-live-new"); !ok || description != "from upstream" {
		t.Fatalf("new slug description = %q, %v", description, ok)
	}
	if description, _ := codexClientCatalogDescription(t, "gpt-5.5"); description != baseDescription {
		t.Fatalf("live template replaced the base template for gpt-5.5: %q", description)
	}
	if _, ok := codexClientCatalogDescription(t, "gpt-live-invalid"); ok {
		t.Fatal("invalid live template was served")
	}
	revision = GetCodexClientModelsRevision()
	MergeCodexClientLiveModels([]map[string]any{codexLiveTestEntry("gpt-live-new", "from upstream")})
	if GetCodexClientModelsRevision() != revision {
		t.Fatal("re-merging the same template changed the catalog")
	}

	// A remote catalog refresh keeps live-only slugs.
	if _, err := loadCodexClientModelsFromBytes(embeddedCodexClientModelsJSON, "test"); err != nil {
		t.Fatalf("reload base: %v", err)
	}
	if _, ok := codexClientCatalogDescription(t, "gpt-live-new"); !ok {
		t.Fatal("base reload dropped the live slug")
	}
}

func TestCodexModelInfoFromClientEntry(t *testing.T) {
	entry := codexLiveTestEntry("gpt-live-info", "d")
	entry["input_modalities"] = []any{"text", "image", "audio"}
	entry["web_search_tool_type"] = "text_and_image"
	entry["supported_reasoning_levels"] = []any{
		map[string]any{"effort": "low"}, map[string]any{"effort": "ultra"}, map[string]any{"effort": "persistent"},
	}
	info := CodexModelInfoFromClientEntry(entry)
	if info == nil || info.ContextLength != 272000 || info.OwnedBy != "openai" {
		t.Fatalf("info = %+v", info)
	}
	if strings.Join(info.SupportedInputModalities, ",") != "text,image" {
		t.Fatalf("input modalities = %v", info.SupportedInputModalities)
	}
	if info.Thinking == nil || strings.Join(info.Thinking.Levels, ",") != "low" {
		t.Fatalf("thinking = %+v", info.Thinking)
	}
	if info.NativeCapabilities == nil || info.NativeCapabilities.WebSearch == nil || !*info.NativeCapabilities.WebSearch {
		t.Fatal("web search capability missing")
	}

	entry["visibility"] = "hide"
	if CodexModelInfoFromClientEntry(entry) != nil {
		t.Fatal("hidden entry produced a model")
	}
}
