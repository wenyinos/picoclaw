package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strconv"
	"strings"
	"sync"

	"github.com/sipeed/picoclaw/pkg/config"
	"github.com/sipeed/picoclaw/pkg/logger"
	"github.com/sipeed/picoclaw/pkg/providers"
)

// handleListModels returns all model_list entries with masked API keys.
//
//	GET /api/models
func (h *Handler) handleListModels(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to load config: %v", err), http.StatusInternalServerError)
		return
	}

	// Normalize legacy provider/model storage in memory so GET can round-trip
	// through the current API shape without mutating the on-disk config.
	normalizeStoredModelProviders(cfg)
	normalizeDefaultChainReferences(cfg)

	defaultModel := cfg.Agents.Defaults.GetModelName()
	fallbackChain := cfg.Agents.Defaults.ModelFallbacks
	modelStatuses := make([]modelConfigurationSummary, len(cfg.ModelList))

	var wg sync.WaitGroup
	wg.Add(len(cfg.ModelList))
	for i, m := range cfg.ModelList {
		go func(i int, m *config.ModelConfig) {
			defer wg.Done()
			modelStatuses[i] = modelConfigurationStatus(m)
		}(i, m)
	}
	wg.Wait()

	models := make([]modelResponse, 0, len(cfg.ModelList))
	for i, m := range cfg.ModelList {
		provider, modelID := providers.ExtractProtocol(m)
		models = append(models, modelResponse{
			Index:               i,
			ModelName:           m.ModelName,
			Provider:            provider,
			Model:               modelID,
			APIBase:             m.APIBase,
			APIKey:              maskAPIKey(m.APIKey()),
			Proxy:               m.Proxy,
			ConnectMode:         m.ConnectMode,
			Workspace:           m.Workspace,
			RPM:                 m.RPM,
			MaxTokensField:      m.MaxTokensField,
			RequestTimeout:      m.RequestTimeout,
			ThinkingLevel:       m.ThinkingLevel,
			ToolSchemaTransform: m.ToolSchemaTransform,
			Streaming:           m.Streaming,
			ExtraBody:           m.ExtraBody,
			CustomHeaders:       m.CustomHeaders,
			UserAgent:           m.UserAgent,
			Enabled:             m.Enabled,
			Available:           modelStatuses[i].Available,
			Status:              modelStatuses[i].Status,
			IsDefault:           m.ModelName == defaultModel,
			IsVirtual:           m.IsVirtual(),
			DefaultModelAllowed: defaultModelAllowedForModelConfig(m, defaultChainProvider(cfg)),
		})
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(map[string]any{
		"models":           models,
		"total":            len(models),
		"default_model":    defaultModel,
		"default_provider": defaultChainProvider(cfg),
		"fallback_chain":   fallbackChain,
		"provider_options": modelProviderOptionsForResponse(),
	})
}

// handleGetDefaultChain returns the persisted default model and fallback chain.
//
//	GET /api/models/default-chain
func (h *Handler) handleGetDefaultChain(w http.ResponseWriter, r *http.Request) {
	cfg, err := config.LoadConfig(h.configPath)
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to load config: %v", err), http.StatusInternalServerError)
		return
	}
	normalizeStoredModelProviders(cfg)
	normalizeDefaultChainReferences(cfg)

	resp := defaultChainResponse{
		DefaultModel:  strings.TrimSpace(cfg.Agents.Defaults.GetModelName()),
		FallbackChain: trimModelNameList(cfg.Agents.Defaults.ModelFallbacks),
	}

	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(resp)
}

// handleAddModel appends a new model configuration entry.
//
//	POST /api/models
func (h *Handler) handleAddModel(w http.ResponseWriter, r *http.Request) {
	body, err := readBodyWithLimit(w, r, defaultMaxJSONBodyBytes)
	if err != nil {
		writeBodyDecodeError(w, err)
		return
	}

	type custom struct {
		config.ModelConfig
		APIKey string `json:"api_key"`
	}

	var mc custom
	if err = json.Unmarshal(body, &mc); err != nil {
		http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
		return
	}

	if mc.APIKey != "" {
		mc.ModelConfig.SetAPIKey(mc.APIKey)
	}

	var (
		badRequestErr error
		newIndex      int
	)
	err = h.updateConfigLocked(r.Context(), func(cfg *config.Config) error {
		normalizeIncomingModelConfig(&mc.ModelConfig, defaultChainProvider(cfg))
		if validateErr := validateIncomingModelConfig(&mc.ModelConfig, nil); validateErr != nil {
			badRequestErr = fmt.Errorf("Validation error: %v", validateErr)
			return errConfigValidationFailed
		}

		cfg.ModelList = append(cfg.ModelList, &mc.ModelConfig)
		normalizeStoredModelProviders(cfg)
		normalizeDefaultChainReferences(cfg)
		newIndex = len(cfg.ModelList) - 1
		return nil
	})
	if badRequestErr != nil {
		http.Error(w, badRequestErr.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to save config: %v", err), http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, map[string]any{
		"status": "ok",
		"index":  newIndex,
	})
}

// handleUpdateModel replaces a model configuration entry at the given index.
// If the request body omits api_key (or sends an empty string), the existing
// stored key is preserved so callers can update only api_base / proxy without
// exposing or clearing the secret.
//
//	PUT /api/models/{index}
func (h *Handler) handleUpdateModel(w http.ResponseWriter, r *http.Request) {
	idx, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		http.Error(w, "Invalid index", http.StatusBadRequest)
		return
	}

	body, err := readBodyWithLimit(w, r, defaultMaxJSONBodyBytes)
	if err != nil {
		writeBodyDecodeError(w, err)
		return
	}

	var rawFields map[string]json.RawMessage
	if err = json.Unmarshal(body, &rawFields); err != nil {
		http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
		return
	}

	type custom struct {
		config.ModelConfig
		APIKey string `json:"api_key"`
	}

	var mc custom
	if err = json.Unmarshal(body, &mc); err != nil {
		http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
		return
	}

	var (
		statusErr                error
		statusCode               int
		oldModelName             string
		newModelName             string
		defaultReferenceRenamed  bool
		fallbackReferenceRenamed bool
	)
	err = h.updateConfigLocked(r.Context(), func(cfg *config.Config) error {
		normalizeStoredModelProviders(cfg)

		if idx < 0 || idx >= len(cfg.ModelList) {
			statusCode = http.StatusNotFound
			statusErr = fmt.Errorf("Index %d out of range (0-%d)", idx, len(cfg.ModelList)-1)
			return errConfigValidationFailed
		}
		oldModelName = strings.TrimSpace(cfg.ModelList[idx].ModelName)
		modelCfg := mc.ModelConfig

		// Preserve the existing API key when the caller omits it (empty string).
		// This lets the UI update api_base / proxy without clearing the stored secret.
		if mc.APIKey == "" {
			modelCfg.SetAPIKey(cfg.ModelList[idx].APIKey())
		} else {
			modelCfg.SetAPIKey(mc.APIKey)
		}
		// Preserve existing ExtraBody when omitted (nil), but clear it when
		// the frontend sends an empty object {} to indicate the field should
		// be removed.
		if modelCfg.ExtraBody == nil {
			modelCfg.ExtraBody = cfg.ModelList[idx].ExtraBody
		} else if len(modelCfg.ExtraBody) == 0 {
			modelCfg.ExtraBody = nil
		}
		// Preserve existing CustomHeaders when omitted (nil), but clear it when
		// the frontend sends an empty object {} to indicate the field should
		// be removed.
		if modelCfg.CustomHeaders == nil {
			modelCfg.CustomHeaders = cfg.ModelList[idx].CustomHeaders
		} else if len(modelCfg.CustomHeaders) == 0 {
			modelCfg.CustomHeaders = nil
		}
		if _, ok := rawFields["tool_schema_transform"]; !ok {
			modelCfg.ToolSchemaTransform = cfg.ModelList[idx].ToolSchemaTransform
		}
		if _, ok := rawFields["streaming"]; !ok {
			modelCfg.Streaming = cfg.ModelList[idx].Streaming
		}
		if _, ok := rawFields["user_agent"]; !ok {
			modelCfg.UserAgent = cfg.ModelList[idx].UserAgent
		}
		// Preserve the existing Provider when the caller omits it. This keeps the
		// update API backward-compatible for clients that haven't started sending
		// the new field yet, while still allowing explicit clearing via "".
		if _, ok := rawFields["provider"]; !ok {
			modelCfg.Provider = cfg.ModelList[idx].Provider
			// Older clients still round-trip the legacy model field only. When the
			// stored config encodes provider/model in Model and has no explicit
			// Provider field yet, continue preserving that hidden provider prefix.
			// This keeps provider-omitted updates backward-compatible even when an
			// older client edits the visible model ID.
			if strings.TrimSpace(cfg.ModelList[idx].Provider) == "" {
				existingRawModel := strings.TrimSpace(cfg.ModelList[idx].Model)
				incomingModel := strings.TrimSpace(modelCfg.Model)
				existingProtocol, existingModelID := providers.ExtractProtocol(cfg.ModelList[idx])
				if existingRawModel != "" && existingRawModel != existingModelID && incomingModel != "" {
					if incomingModel == existingModelID {
						modelCfg.Model = existingRawModel
					} else if strings.Contains(incomingModel, "/") && !strings.Contains(existingModelID, "/") {
						// Older clients never saw the hidden provider prefix for simple
						// legacy entries such as "openai/gpt-4o". If they now send an
						// explicit provider/model string, treat it as the caller's full
						// intent instead of re-applying the old hidden prefix.
						modelCfg.Model = incomingModel
					} else if !strings.HasPrefix(incomingModel, existingProtocol+"/") {
						modelCfg.Model = existingProtocol + "/" + incomingModel
					}
				}
			}
		}

		normalizeIncomingModelConfig(&modelCfg, defaultChainProvider(cfg))
		if validateErr := validateIncomingModelConfig(&modelCfg, cfg.ModelList[idx]); validateErr != nil {
			statusCode = http.StatusBadRequest
			statusErr = fmt.Errorf("Validation error: %v", validateErr)
			return errConfigValidationFailed
		}
		newModelName = strings.TrimSpace(modelCfg.ModelName)
		defaultReferenceRenamed = false
		fallbackReferenceRenamed = false
		if oldModelName != "" && newModelName != "" && oldModelName != newModelName {
			remainingOldNameModels := modelConfigsByNameExceptIndex(cfg, oldModelName, idx)
			if err := validateDefaultChainModelSet(
				oldModelName,
				remainingOldNameModels,
				true,
				defaultChainProvider(cfg),
			); err != nil {
				defaultReferenceRenamed = true
				if strings.TrimSpace(cfg.Agents.Defaults.ModelName) == oldModelName {
					cfg.Agents.Defaults.ModelName = newModelName
				}
			}
			if err := validateDefaultChainModelSet(
				oldModelName,
				remainingOldNameModels,
				false,
				defaultChainProvider(cfg),
			); err != nil {
				fallbackReferenceRenamed = true
				cfg.Agents.Defaults.ModelFallbacks = replaceModelName(
					cfg.Agents.Defaults.ModelFallbacks,
					oldModelName,
					newModelName,
				)
			}
		}
		cfg.ModelList[idx] = &modelCfg
		normalizeStoredModelProviders(cfg)
		normalizeDefaultChainReferences(cfg)

		logger.Debugf("update model config: index=%d model_name=%q model=%q", idx, modelCfg.ModelName, modelCfg.Model)
		return nil
	})
	if statusErr != nil {
		http.Error(w, statusErr.Error(), statusCode)
		return
	}
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to save config: %v", err), http.StatusInternalServerError)
		return
	}

	response := map[string]any{"status": "ok"}
	if oldModelName != "" && newModelName != "" && oldModelName != newModelName {
		response["reference_rename"] = map[string]any{
			"from":     oldModelName,
			"to":       newModelName,
			"default":  defaultReferenceRenamed,
			"fallback": fallbackReferenceRenamed,
		}
	}
	writeJSON(w, http.StatusOK, response)
}

// handleDeleteModel removes a model configuration entry at the given index.
//
//	DELETE /api/models/{index}
func (h *Handler) handleDeleteModel(w http.ResponseWriter, r *http.Request) {
	idx, err := strconv.Atoi(r.PathValue("index"))
	if err != nil {
		http.Error(w, "Invalid index", http.StatusBadRequest)
		return
	}

	var notFoundErr error
	err = h.updateConfigLocked(r.Context(), func(cfg *config.Config) error {
		normalizeStoredModelNames(cfg)

		if idx < 0 || idx >= len(cfg.ModelList) {
			notFoundErr = fmt.Errorf("Index %d out of range (0-%d)", idx, len(cfg.ModelList)-1)
			return errConfigValidationFailed
		}

		deletedModelName := strings.TrimSpace(cfg.ModelList[idx].ModelName)

		cfg.ModelList = append(cfg.ModelList[:idx], cfg.ModelList[idx+1:]...)

		if deletedModelName != "" {
			remainingModels := modelConfigsByName(cfg)[deletedModelName]
			if strings.TrimSpace(cfg.Agents.Defaults.ModelName) == deletedModelName {
				if err := validateDefaultChainModelSet(
					deletedModelName,
					remainingModels,
					true,
					defaultChainProvider(cfg),
				); err != nil {
					cfg.Agents.Defaults.ModelName = ""
				}
			}
			if err := validateDefaultChainModelSet(
				deletedModelName,
				remainingModels,
				false,
				defaultChainProvider(cfg),
			); err != nil {
				cfg.Agents.Defaults.ModelFallbacks = removeModelName(
					cfg.Agents.Defaults.ModelFallbacks,
					deletedModelName,
				)
			}
		}
		normalizeDefaultChainReferences(cfg)
		return nil
	})
	if notFoundErr != nil {
		http.Error(w, notFoundErr.Error(), http.StatusNotFound)
		return
	}
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to save config: %v", err), http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{"status": "ok"})
}

func removeModelName(names []string, target string) []string {
	target = strings.TrimSpace(target)
	if target == "" || len(names) == 0 {
		return names
	}
	filtered := make([]string, 0, len(names))
	for _, name := range names {
		if strings.TrimSpace(name) == target {
			continue
		}
		filtered = append(filtered, name)
	}
	return filtered
}

func replaceModelName(names []string, oldName string, newName string) []string {
	oldName = strings.TrimSpace(oldName)
	newName = strings.TrimSpace(newName)
	if oldName == "" || oldName == newName || len(names) == 0 {
		return names
	}
	replaced := make([]string, 0, len(names))
	for _, name := range names {
		if strings.TrimSpace(name) == oldName {
			replaced = append(replaced, newName)
			continue
		}
		replaced = append(replaced, name)
	}
	return replaced
}

// handleSetDefaultModel sets the default model for all agents.
//
//	POST /api/models/default
func (h *Handler) handleSetDefaultModel(w http.ResponseWriter, r *http.Request) {
	body, err := readBodyWithLimit(w, r, defaultMaxJSONBodyBytes)
	if err != nil {
		writeBodyDecodeError(w, err)
		return
	}

	var req struct {
		ModelName string `json:"model_name"`
	}
	if err = json.Unmarshal(body, &req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
		return
	}

	modelName := strings.TrimSpace(req.ModelName)
	if modelName == "" {
		http.Error(w, "model_name is required", http.StatusBadRequest)
		return
	}

	var (
		statusErr  error
		statusCode int
	)
	err = h.updateConfigLocked(r.Context(), func(cfg *config.Config) error {
		normalizeStoredModelNames(cfg)

		// Keep this legacy endpoint alias-only. Raw references are managed by the
		// default-chain endpoint and may already exist in persisted configuration.
		if validateErr := validateDefaultChainModelSet(
			modelName,
			modelConfigsByName(cfg)[modelName],
			true,
			defaultChainProvider(cfg),
		); validateErr != nil {
			statusCode = http.StatusBadRequest
			if strings.Contains(validateErr.Error(), "not found in model_list") {
				statusCode = http.StatusNotFound
			}
			statusErr = validateErr
			return errConfigValidationFailed
		}

		cfg.Agents.Defaults.ModelName = modelName
		cfg.Agents.Defaults.ModelFallbacks = removeModelName(cfg.Agents.Defaults.ModelFallbacks, modelName)
		normalizeDefaultChainReferences(cfg)
		return nil
	})
	if statusErr != nil {
		http.Error(w, statusErr.Error(), statusCode)
		return
	}
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to save config: %v", err), http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, map[string]string{
		"status":        "ok",
		"default_model": modelName,
	})
}

// handleUpdateDefaultChain updates the persisted default model and fallback chain.
//
//	PUT /api/models/default-chain
func (h *Handler) handleUpdateDefaultChain(w http.ResponseWriter, r *http.Request) {
	body, err := readBodyWithLimit(w, r, defaultMaxJSONBodyBytes)
	if err != nil {
		writeBodyDecodeError(w, err)
		return
	}

	var req defaultChainRequest
	if err = json.Unmarshal(body, &req); err != nil {
		http.Error(w, fmt.Sprintf("Invalid JSON: %v", err), http.StatusBadRequest)
		return
	}

	var (
		badRequestErr error
		defaultModel  string
		fallbacks     []string
	)
	err = h.updateConfigLocked(r.Context(), func(cfg *config.Config) error {
		normalizeStoredModelNames(cfg)

		defaultModel = strings.TrimSpace(req.DefaultModel)
		validatedFallbacks, validateErr := validateDefaultModelChain(cfg, defaultModel, req.FallbackChain)
		if validateErr != nil {
			badRequestErr = fmt.Errorf("Validation error: %v", validateErr)
			return errConfigValidationFailed
		}
		fallbacks = validatedFallbacks

		cfg.Agents.Defaults.ModelName = defaultModel
		cfg.Agents.Defaults.ModelFallbacks = fallbacks
		return nil
	})
	if badRequestErr != nil {
		http.Error(w, badRequestErr.Error(), http.StatusBadRequest)
		return
	}
	if err != nil {
		http.Error(w, fmt.Sprintf("Failed to save config: %v", err), http.StatusInternalServerError)
		return
	}

	writeJSON(w, http.StatusOK, defaultChainResponse{
		DefaultModel:  defaultModel,
		FallbackChain: fallbacks,
	})
}

// maskAPIKey returns a masked version of an API key for safe display.
// Keys longer than 12 chars show prefix + last 4 chars: "sk-****abcd".
// Keys 9-12 chars show prefix + last 2 chars: "sk-****cd".
// Shorter keys are fully masked as "****".
// Empty keys return empty string.
// Ensure at least 40% of the key will not be displayed.
func maskAPIKey(key string) string {
	if key == "" {
		return ""
	}

	if len(key) <= 8 {
		return "****"
	}

	// Show first 3 chars and last 2 chars
	if len(key) <= 12 {
		return key[:3] + "****" + key[len(key)-2:]
	}

	// Show first 3 chars and last 4 chars
	return key[:3] + "****" + key[len(key)-4:]
}
