package registry

import (
	"bytes"
	_ "embed"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"

	"github.com/MoeForge/moego/json"
	"github.com/MoeForge/moego/ojson"
	log "github.com/sirupsen/logrus"
)

//go:embed models/codex_client_models.json
var embeddedCodexClientModelsJSON []byte

type codexClientModelsPayload struct {
	Models []map[string]any `json:"models"`
}

type codexClientModelsStore struct {
	mu sync.RWMutex
	// base is the validated embedded or remote catalog.
	base []byte
	// live holds templates from the upstream Codex models API, keyed by slug.
	// Only slugs missing from base are added to data.
	live map[string]map[string]any
	// data is base plus the live templates it lacks.
	data              []byte
	revision          uint64
	responsesLiteMap  map[string]bool
	thinkingLevelsMap map[string][]string
}

var codexClientCatalogStore = &codexClientModelsStore{}

func init() {
	if _, err := loadCodexClientModelsFromBytes(embeddedCodexClientModelsJSON, "embed"); err != nil {
		log.Warnf("registry: failed to parse embedded codex_client_models.json (Codex client catalog will remain unavailable until a valid remote refresh): %v", err)
	}
}

// GetCodexClientModelsJSON returns the current Codex client model catalog.
func GetCodexClientModelsJSON() []byte {
	data, _ := GetCodexClientModelsSnapshot()
	return data
}

// GetCodexClientModelsRevision returns the current revision of the Codex client model catalog.
func GetCodexClientModelsRevision() uint64 {
	codexClientCatalogStore.mu.RLock()
	defer codexClientCatalogStore.mu.RUnlock()
	return codexClientCatalogStore.revision
}

// GetCodexClientModelsSnapshot returns a consistent catalog copy and revision.
// The revision changes only when validated catalog content changes.
func GetCodexClientModelsSnapshot() ([]byte, uint64) {
	codexClientCatalogStore.mu.RLock()
	defer codexClientCatalogStore.mu.RUnlock()
	return append([]byte(nil), codexClientCatalogStore.data...), codexClientCatalogStore.revision
}

// CodexClientModelUsesResponsesLite reports whether slug is marked
// use_responses_lite in the active Codex client model catalog.
func CodexClientModelUsesResponsesLite(slug string) bool {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if slug == "" {
		return false
	}
	codexClientCatalogStore.mu.RLock()
	defer codexClientCatalogStore.mu.RUnlock()
	return codexClientCatalogStore.responsesLiteMap[slug]
}

// CodexClientModelThinkingLevels returns a copy of the supported reasoning
// levels for slug in the active Codex client model catalog, or nil if absent.
func CodexClientModelThinkingLevels(slug string) []string {
	slug = strings.ToLower(strings.TrimSpace(slug))
	if slug == "" {
		return nil
	}
	codexClientCatalogStore.mu.RLock()
	defer codexClientCatalogStore.mu.RUnlock()
	levels := codexClientCatalogStore.thinkingLevelsMap[slug]
	if len(levels) == 0 {
		return nil
	}
	return append([]string(nil), levels...)
}

func loadCodexClientModelsFromBytes(data []byte, source string) (bool, error) {
	if _, _, err := parseAndValidateCodexClientModelsJSON(data); err != nil {
		return false, fmt.Errorf("%s: %w", source, err)
	}
	codexClientCatalogStore.mu.Lock()
	defer codexClientCatalogStore.mu.Unlock()
	codexClientCatalogStore.base = append([]byte(nil), data...)
	return codexClientCatalogStore.publishLocked()
}

// MergeCodexClientLiveModels records Codex client templates returned by the
// upstream Codex models API. Slugs the base catalog lacks are served from these
// templates, so new upstream models appear without a catalog release. Entries
// that fail catalog validation are skipped. It returns the accepted entries.
func MergeCodexClientLiveModels(entries []map[string]any) []map[string]any {
	accepted := make([]map[string]any, 0, len(entries))
	for _, entry := range entries {
		slug, err := requiredCodexClientModelString(entry, "slug")
		if err != nil {
			continue
		}
		if err = validateCodexClientModel(entry); err != nil {
			log.Debugf("registry: skipping live Codex model %q: %v", slug, err)
			continue
		}
		accepted = append(accepted, entry)
	}
	if len(accepted) == 0 {
		return accepted
	}
	codexClientCatalogStore.mu.Lock()
	defer codexClientCatalogStore.mu.Unlock()
	if codexClientCatalogStore.live == nil {
		codexClientCatalogStore.live = make(map[string]map[string]any, len(accepted))
	}
	for _, entry := range accepted {
		slug, _ := requiredCodexClientModelString(entry, "slug")
		codexClientCatalogStore.live[slug] = entry
	}
	if _, err := codexClientCatalogStore.publishLocked(); err != nil {
		log.Warnf("registry: failed to merge live Codex models: %v", err)
	}
	return accepted
}

// publishLocked rebuilds data from base and live. The caller holds mu.
func (s *codexClientModelsStore) publishLocked() (bool, error) {
	merged, err := mergeCodexClientLiveTemplates(s.base, s.live)
	if err != nil {
		return false, err
	}
	responsesLiteMap, thinkingLevelsMap, err := parseAndValidateCodexClientModelsJSON(merged)
	if err != nil {
		return false, err
	}
	if bytes.Equal(s.data, merged) {
		return false, nil
	}
	s.data = merged
	s.responsesLiteMap = responsesLiteMap
	s.thinkingLevelsMap = thinkingLevelsMap
	s.revision++
	return true, nil
}

// mergeCodexClientLiveTemplates appends live templates whose slug base lacks,
// in slug order. base is returned unchanged when nothing is missing.
func mergeCodexClientLiveTemplates(base []byte, live map[string]map[string]any) ([]byte, error) {
	if len(live) == 0 {
		return base, nil
	}
	var payload codexClientModelsPayload
	if err := json.Unmarshal(base, &payload); err != nil {
		return nil, fmt.Errorf("decode Codex client model catalog: %w", err)
	}
	known := make(map[string]struct{}, len(payload.Models))
	for _, model := range payload.Models {
		if slug, ok := model["slug"].(string); ok {
			known[strings.TrimSpace(slug)] = struct{}{}
		}
	}
	missing := make([]string, 0, len(live))
	for slug := range live {
		if _, ok := known[slug]; !ok {
			missing = append(missing, slug)
		}
	}
	if len(missing) == 0 {
		return base, nil
	}
	sort.Strings(missing)
	doc := ojson.NewDoc(base)
	for _, slug := range missing {
		raw, err := json.Marshal(live[slug])
		if err != nil {
			return nil, fmt.Errorf("encode live Codex model %q: %w", slug, err)
		}
		if err = doc.SetRawBytes("models.-1", raw); err != nil {
			return nil, fmt.Errorf("append live Codex model %q: %w", slug, err)
		}
	}
	return doc.Bytes(), nil
}

// ValidateCodexClientModelsJSON validates the fields required to serve a
// complete Codex client model catalog.
func ValidateCodexClientModelsJSON(data []byte) error {
	_, _, err := parseAndValidateCodexClientModelsJSON(data)
	return err
}

func parseAndValidateCodexClientModelsJSON(data []byte) (map[string]bool, map[string][]string, error) {
	var payload codexClientModelsPayload
	if err := json.Unmarshal(data, &payload); err != nil {
		return nil, nil, fmt.Errorf("decode Codex client model catalog: %w", err)
	}
	if len(payload.Models) == 0 {
		return nil, nil, fmt.Errorf("Codex client model catalog has no models")
	}

	seen := make(map[string]struct{}, len(payload.Models))
	responsesLiteMap := make(map[string]bool, len(payload.Models))
	thinkingLevelsMap := make(map[string][]string, len(payload.Models))
	for i, model := range payload.Models {
		slug, err := requiredCodexClientModelString(model, "slug")
		if err != nil {
			return nil, nil, fmt.Errorf("Codex client model catalog models[%d]: %w", i, err)
		}
		if _, exists := seen[slug]; exists {
			return nil, nil, fmt.Errorf("Codex client model catalog contains duplicate slug %q", slug)
		}
		seen[slug] = struct{}{}

		if err = validateCodexClientModel(model); err != nil {
			return nil, nil, fmt.Errorf("Codex client model catalog model %q: %w", slug, err)
		}
		lowerSlug := strings.ToLower(slug)
		if lite, ok := model["use_responses_lite"].(bool); ok && lite {
			responsesLiteMap[lowerSlug] = true
		}
		if rawLevels, ok := model["supported_reasoning_levels"].([]any); ok {
			levels := make([]string, 0, len(rawLevels))
			for _, rawLevel := range rawLevels {
				if entry, okMap := rawLevel.(map[string]any); okMap {
					if effort, okEffort := entry["effort"].(string); okEffort && strings.TrimSpace(effort) != "" {
						levels = append(levels, strings.TrimSpace(effort))
					}
				}
			}
			if len(levels) > 0 {
				thinkingLevelsMap[lowerSlug] = levels
			}
		}
	}
	return responsesLiteMap, thinkingLevelsMap, nil
}

func validateCodexClientModel(model map[string]any) error {
	for _, field := range []string{
		"display_name",
		"description",
		"base_instructions",
		"minimal_client_version",
		"visibility",
		"default_reasoning_level",
	} {
		if _, err := requiredCodexClientModelString(model, field); err != nil {
			return err
		}
	}

	contextWindow, err := requiredCodexClientModelInteger(model, "context_window", true)
	if err != nil {
		return err
	}
	maxContextWindow, err := requiredCodexClientModelInteger(model, "max_context_window", true)
	if err != nil {
		return err
	}
	if contextWindow > maxContextWindow {
		return fmt.Errorf("context_window %d exceeds max_context_window %d", contextWindow, maxContextWindow)
	}
	if _, err = requiredCodexClientModelInteger(model, "priority", false); err != nil {
		return err
	}

	levels, ok := model["supported_reasoning_levels"].([]any)
	if !ok || len(levels) == 0 {
		return fmt.Errorf("field %q must be a non-empty array", "supported_reasoning_levels")
	}
	seenLevels := make(map[string]struct{}, len(levels))
	for i, rawLevel := range levels {
		level, ok := rawLevel.(map[string]any)
		if !ok {
			return fmt.Errorf("field %q entry %d must be an object", "supported_reasoning_levels", i)
		}
		effort, errEffort := requiredCodexClientModelString(level, "effort")
		if errEffort != nil {
			return fmt.Errorf("field %q entry %d: %w", "supported_reasoning_levels", i, errEffort)
		}
		if _, exists := seenLevels[effort]; exists {
			return fmt.Errorf("field %q contains duplicate effort %q", "supported_reasoning_levels", effort)
		}
		seenLevels[effort] = struct{}{}
	}
	defaultLevel, _ := requiredCodexClientModelString(model, "default_reasoning_level")
	if _, ok = seenLevels[defaultLevel]; !ok {
		return fmt.Errorf("default_reasoning_level %q is not listed in supported_reasoning_levels", defaultLevel)
	}
	return nil
}

func requiredCodexClientModelString(model map[string]any, field string) (string, error) {
	value, ok := model[field].(string)
	value = strings.TrimSpace(value)
	if !ok || value == "" {
		return "", fmt.Errorf("field %q must be a non-empty string", field)
	}
	return value, nil
}

func requiredCodexClientModelInteger(model map[string]any, field string, positive bool) (int64, error) {
	value, ok := model[field].(float64)
	if !ok || math.IsNaN(value) || math.IsInf(value, 0) || math.Trunc(value) != value || value > math.MaxInt64 {
		return 0, fmt.Errorf("field %q must be an integer", field)
	}
	if positive && value <= 0 {
		return 0, fmt.Errorf("field %q must be positive", field)
	}
	if !positive && value < 0 {
		return 0, fmt.Errorf("field %q must not be negative", field)
	}
	return int64(value), nil
}
