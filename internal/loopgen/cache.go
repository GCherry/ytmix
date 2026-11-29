package loopgen

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// CacheMetadata is persisted alongside loop.mp4 in the content-addressed cache directory.
// It never stores API keys or credentials.
type CacheMetadata struct {
	CacheKey    string    `json:"cacheKey"`
	ProviderID  string    `json:"providerId"`
	ModelID     string    `json:"modelId"`
	Prompt      string    `json:"prompt"`
	DurationSec float64   `json:"durationSec"`
	Resolution  string    `json:"resolution"`
	CostUSD     float64   `json:"costUsd"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Cache manages content-addressed local loop assets under os.UserCacheDir()/ytmix/loops/<sha256>/.
type Cache struct {
	BaseDir string
}

// DefaultCacheDir resolves the OS-appropriate local cache directory for ytmix loop assets.
func DefaultCacheDir() (string, error) {
	base, err := os.UserCacheDir()
	if err != nil {
		return "", fmt.Errorf("resolve user cache dir: %w", err)
	}
	return filepath.Join(base, "ytmix", "loops"), nil
}

// NewCache creates a Cache rooted at baseDir (defaulting to DefaultCacheDir when empty).
func NewCache(baseDir string) (*Cache, error) {
	if strings.TrimSpace(baseDir) == "" {
		var err error
		baseDir, err = DefaultCacheDir()
		if err != nil {
			return nil, err
		}
	}
	if err := os.MkdirAll(baseDir, 0o700); err != nil {
		return nil, fmt.Errorf("create loop cache dir: %w", err)
	}
	return &Cache{BaseDir: baseDir}, nil
}

// ComputeCacheKey computes a deterministic SHA-256 hex digest over all request parameters and
// source media bytes (excluding secrets) so unchanged loops never re-generate or re-bill.
func ComputeCacheKey(req GenerateRequest, sourceBytes, refVideoBytes []byte) string {
	h := sha256.New()
	writeField := func(k, v string) {
		_, _ = io.WriteString(h, k)
		_, _ = io.WriteString(h, "=")
		_, _ = io.WriteString(h, v)
		_, _ = io.WriteString(h, "\n")
	}
	writeField("provider", strings.ToLower(strings.TrimSpace(req.ProviderID)))
	writeField("model", strings.TrimSpace(req.ModelID))
	writeField("prompt", strings.TrimSpace(req.Prompt))
	writeField("preset", string(NormalizeMotionPreset(req.MotionPreset, req.MotionSubtlety)))
	writeField("subtlety", fmt.Sprintf("%d", req.MotionSubtlety))
	writeField("duration", fmt.Sprintf("%.2f", ClampDurationSec(req.DurationSec)))
	writeField("resolution", NormalizeResolution(req.Resolution))
	writeField("lock", fmt.Sprintf("%t", req.LockStartEndFrame))
	writeField("seam", fmt.Sprintf("%t:%.2f", req.AutoSeamPolish, req.SeamOverlapSec))
	writeField("beat", fmt.Sprintf("%t:%.1f", req.FollowTrackBeat, req.TrackBPM))

	srcSum := sha256.Sum256(sourceBytes)
	writeField("src_sha256", hex.EncodeToString(srcSum[:]))
	if len(refVideoBytes) > 0 {
		refSum := sha256.Sum256(refVideoBytes)
		writeField("ref_sha256", hex.EncodeToString(refSum[:]))
	}
	return hex.EncodeToString(h.Sum(nil))
}

func isValidCacheKey(key string) bool {
	if len(key) != 64 {
		return false
	}
	for _, r := range key {
		if (r < '0' || r > '9') && (r < 'a' || r > 'f') {
			return false
		}
	}
	return true
}

// Lookup returns the cached loop.mp4 absolute path and metadata if present.
func (c *Cache) Lookup(key string) (string, CacheMetadata, bool) {
	if c == nil || !isValidCacheKey(key) {
		return "", CacheMetadata{}, false
	}
	root, err := os.OpenRoot(c.BaseDir)
	if err != nil {
		return "", CacheMetadata{}, false
	}
	defer func() { _ = root.Close() }()

	mp4Rel := filepath.Join(key, "loop.mp4")
	info, err := root.Stat(mp4Rel)
	if err != nil || info.IsDir() || info.Size() == 0 {
		return "", CacheMetadata{}, false
	}

	var meta CacheMetadata
	if metaBytes, err := root.ReadFile(filepath.Join(key, "meta.json")); err == nil {
		_ = json.Unmarshal(metaBytes, &meta)
	}
	if meta.CacheKey == "" {
		meta.CacheKey = key
	}
	return filepath.Join(c.BaseDir, key, "loop.mp4"), meta, true
}

// Store writes loop.mp4 and meta.json into BaseDir/<key>/ using os.OpenRoot confinement.
func (c *Cache) Store(key string, mp4Bytes []byte, meta CacheMetadata) (string, error) {
	if c == nil {
		return "", errors.New("loop cache is nil")
	}
	if !isValidCacheKey(key) {
		return "", fmt.Errorf("invalid loop cache key %q", key)
	}
	if len(mp4Bytes) == 0 {
		return "", errors.New("cannot cache empty loop video")
	}
	if err := os.MkdirAll(c.BaseDir, 0o700); err != nil {
		return "", fmt.Errorf("ensure loop cache dir: %w", err)
	}

	root, err := os.OpenRoot(c.BaseDir)
	if err != nil {
		return "", fmt.Errorf("open loop cache root: %w", err)
	}
	defer func() { _ = root.Close() }()

	if err := root.Mkdir(key, 0o700); err != nil && !errors.Is(err, os.ErrExist) {
		return "", fmt.Errorf("create loop cache entry dir: %w", err)
	}
	if err := root.WriteFile(filepath.Join(key, "loop.mp4"), mp4Bytes, 0o600); err != nil {
		return "", fmt.Errorf("write cached loop.mp4: %w", err)
	}

	meta.CacheKey = key
	if meta.CreatedAt.IsZero() {
		meta.CreatedAt = time.Now().UTC()
	}
	metaJSON, err := json.MarshalIndent(meta, "", "  ")
	if err != nil {
		return "", fmt.Errorf("marshal loop cache metadata: %w", err)
	}
	if err := root.WriteFile(filepath.Join(key, "meta.json"), metaJSON, 0o600); err != nil {
		return "", fmt.Errorf("write cached meta.json: %w", err)
	}
	return filepath.Join(c.BaseDir, key, "loop.mp4"), nil
}
