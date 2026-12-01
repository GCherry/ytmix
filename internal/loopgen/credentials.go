package loopgen

import (
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// ProviderKeys holds optional user-supplied BYOK credentials loaded from env vars or local 0600 config.
// Never serialize ProviderKeys into Mix manifests, CLI previews, or SSE telemetry logs.
type ProviderKeys struct {
	GeminiAPIKey string `json:"geminiApiKey,omitempty"`
	FalKey       string `json:"falKey,omitempty"`
}

// ProviderKeyStatus exposes only masked configuration state safe to return over loopback HTTP APIs.
type ProviderKeyStatus struct {
	GeminiConfigured bool   `json:"geminiConfigured"`
	GeminiSource     string `json:"geminiSource,omitempty"` // "env" | "config" | ""
	FalConfigured    bool   `json:"falConfigured"`
	FalSource        string `json:"falSource,omitempty"` // "env" | "config" | ""
}

// DefaultProvidersConfigPath resolves $XDG_CONFIG_HOME/ytmix/providers.json (or OS UserConfigDir).
func DefaultProvidersConfigPath() (string, error) {
	if xdg := strings.TrimSpace(os.Getenv("XDG_CONFIG_HOME")); xdg != "" {
		return filepath.Join(xdg, "ytmix", "providers.json"), nil
	}
	base, err := os.UserConfigDir()
	if err != nil {
		return "", fmt.Errorf("resolve user config dir: %w", err)
	}
	return filepath.Join(base, "ytmix", "providers.json"), nil
}

// ResolveProviderKeys loads BYOK credentials with strict precedence:
// 1. Process env vars (YTMIX_GEMINI_API_KEY / GEMINI_API_KEY, YTMIX_FAL_KEY / FAL_KEY)
// 2. Optional 0600 local config file outside the repo (configPath, or DefaultProvidersConfigPath when empty).
func ResolveProviderKeys(configPath string) (ProviderKeys, ProviderKeyStatus) {
	var fileKeys ProviderKeys
	if strings.TrimSpace(configPath) == "" {
		if p, err := DefaultProvidersConfigPath(); err == nil {
			configPath = p
		}
	}
	if configPath != "" {
		if data, err := readFileConfined(configPath); err == nil {
			_ = json.Unmarshal(data, &fileKeys)
		}
	}

	var keys ProviderKeys
	var status ProviderKeyStatus

	if v := firstNonEmpty(os.Getenv("YTMIX_GEMINI_API_KEY"), os.Getenv("GEMINI_API_KEY")); v != "" {
		keys.GeminiAPIKey = v
		status.GeminiConfigured = true
		status.GeminiSource = "env"
	} else if v := strings.TrimSpace(fileKeys.GeminiAPIKey); v != "" {
		keys.GeminiAPIKey = v
		status.GeminiConfigured = true
		status.GeminiSource = "config"
	}

	if v := firstNonEmpty(os.Getenv("YTMIX_FAL_KEY"), os.Getenv("FAL_KEY")); v != "" {
		keys.FalKey = v
		status.FalConfigured = true
		status.FalSource = "env"
	} else if v := strings.TrimSpace(fileKeys.FalKey); v != "" {
		keys.FalKey = v
		status.FalConfigured = true
		status.FalSource = "config"
	}

	return keys, status
}

// SaveProviderKeys persists user-supplied BYOK credentials to a 0600 file inside a 0700 directory
// using os.OpenRoot confinement. Empty fields preserve existing stored values unless clearEmpty is true.
func SaveProviderKeys(configPath string, update ProviderKeys, clearEmpty bool) error {
	if strings.TrimSpace(configPath) == "" {
		var err error
		configPath, err = DefaultProvidersConfigPath()
		if err != nil {
			return err
		}
	}
	dir := filepath.Dir(configPath)
	base := filepath.Base(configPath)
	if base == "" || base == "." || base == string(filepath.Separator) {
		return errors.New("invalid providers config path")
	}

	var existing ProviderKeys
	if !clearEmpty {
		if data, err := readFileConfined(configPath); err == nil {
			_ = json.Unmarshal(data, &existing)
		}
	}
	if v := strings.TrimSpace(update.GeminiAPIKey); v != "" || clearEmpty {
		existing.GeminiAPIKey = v
	}
	if v := strings.TrimSpace(update.FalKey); v != "" || clearEmpty {
		existing.FalKey = v
	}

	if err := os.MkdirAll(dir, 0o700); err != nil {
		return fmt.Errorf("create providers config dir: %w", err)
	}
	root, err := os.OpenRoot(dir)
	if err != nil {
		return fmt.Errorf("open providers config dir: %w", err)
	}
	defer func() { _ = root.Close() }()

	payload, err := json.MarshalIndent(existing, "", "  ")
	if err != nil {
		return fmt.Errorf("marshal providers config: %w", err)
	}
	if err := root.WriteFile(base, payload, 0o600); err != nil {
		return fmt.Errorf("write providers config: %w", err)
	}
	return nil
}

// RedactSecrets replaces any non-empty secret values in s with "[REDACTED]" so API keys never
// leak into HTTP error responses, CLI previews, or SSE telemetry streams.
func RedactSecrets(s string, secrets ...string) string {
	out := s
	for _, sec := range secrets {
		sec = strings.TrimSpace(sec)
		if len(sec) >= 4 {
			out = strings.ReplaceAll(out, sec, "[REDACTED]")
		}
	}
	return out
}

func readFileConfined(path string) ([]byte, error) {
	dir := filepath.Dir(path)
	base := filepath.Base(path)
	root, err := os.OpenRoot(dir)
	if err != nil {
		return nil, err
	}
	defer func() { _ = root.Close() }()
	return root.ReadFile(base)
}

func firstNonEmpty(vals ...string) string {
	for _, v := range vals {
		if trimmed := strings.TrimSpace(v); trimmed != "" {
			return trimmed
		}
	}
	return ""
}
