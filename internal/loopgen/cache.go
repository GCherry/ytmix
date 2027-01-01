package loopgen

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"sync/atomic"
	"time"
)

// DefaultMaxCacheBytes bounds total on-disk loop cache storage (2 GiB) before oldest entries are evicted.
const DefaultMaxCacheBytes int64 = 2 << 30

var atomicTmpSeq atomic.Uint64

// CacheMetadata is persisted alongside loop.mp4 in the content-addressed cache directory.
// It never stores API keys or credentials.
type CacheMetadata struct {
	CacheKey    string    `json:"cacheKey"`
	ProviderID  string    `json:"providerId"`
	ModelID     string    `json:"modelId"`
	Prompt      string    `json:"prompt"`
	DurationSec float64   `json:"durationSec"`
	Resolution  string    `json:"resolution"`
	Width       int       `json:"width,omitempty"`
	Height      int       `json:"height,omitempty"`
	CostUSD     float64   `json:"costUsd"`
	CreatedAt   time.Time `json:"createdAt"`
}

// Cache manages content-addressed local loop assets under os.UserCacheDir()/ytmix/loops/<sha256>/.
type Cache struct {
	BaseDir  string
	MaxBytes int64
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
	return &Cache{BaseDir: baseDir, MaxBytes: DefaultMaxCacheBytes}, nil
}

// MediaDigests holds precomputed lowercase SHA-256 hex digests for streaming cache-key computation.
type MediaDigests struct {
	SourceImageSHA256 string
	RefVideoSHA256    string
	RefAudioSHA256    string
}

// ComputeCacheKeyWithDigests computes a deterministic SHA-256 hex digest over all request parameters
// and precomputed media SHA-256 digests (excluding secrets) so unchanged loops never re-generate or re-bill.
func ComputeCacheKeyWithDigests(req GenerateRequest, digests MediaDigests) string {
	h := sha256.New()
	writeField := func(k, v string) {
		_, _ = io.WriteString(h, k)
		_, _ = io.WriteString(h, "=")
		_, _ = io.WriteString(h, v)
		_, _ = io.WriteString(h, "\n")
	}
	writeField("provider", NormalizeProviderID(req.ProviderID))
	writeField("model", strings.TrimSpace(req.ModelID))
	writeField("prompt", strings.TrimSpace(req.Prompt))
	writeField("preset", string(NormalizeMotionPreset(req.MotionPreset, req.MotionSubtlety)))
	writeField("effect_style", strings.ToLower(strings.TrimSpace(req.EffectStyle)))
	writeField("layer_mode", strings.ToLower(strings.TrimSpace(req.LayerMode)))
	writeField("subtlety", fmt.Sprintf("%d", req.MotionSubtlety))
	writeField("duration", fmt.Sprintf("%.2f", ClampDurationSec(req.DurationSec)))
	writeField("resolution", NormalizeResolution(req.Resolution))
	writeField("lock", fmt.Sprintf("%t", req.LockStartEndFrame))
	writeField("seam", fmt.Sprintf("%t:%.2f", req.AutoSeamPolish, req.SeamOverlapSec))
	writeField("beat", fmt.Sprintf("%t:%.1f", req.FollowTrackBeat, req.TrackBPM))

	srcDigest := strings.ToLower(strings.TrimSpace(digests.SourceImageSHA256))
	if srcDigest == "" {
		emptySum := sha256.Sum256(nil)
		srcDigest = hex.EncodeToString(emptySum[:])
	}
	writeField("src_sha256", srcDigest)
	if refDigest := strings.ToLower(strings.TrimSpace(digests.RefVideoSHA256)); refDigest != "" {
		writeField("ref_sha256", refDigest)
	}
	if audDigest := strings.ToLower(strings.TrimSpace(digests.RefAudioSHA256)); audDigest != "" {
		writeField("aud_sha256", audDigest)
	}
	return hex.EncodeToString(h.Sum(nil))
}

// ComputeCacheKey computes a deterministic SHA-256 hex digest over all request parameters and
// source media bytes (excluding secrets) so unchanged loops never re-generate or re-bill.
func ComputeCacheKey(req GenerateRequest, sourceBytes, refVideoBytes []byte) string {
	srcSum := sha256.Sum256(sourceBytes)
	digests := MediaDigests{
		SourceImageSHA256: hex.EncodeToString(srcSum[:]),
	}
	if len(refVideoBytes) > 0 {
		refSum := sha256.Sum256(refVideoBytes)
		digests.RefVideoSHA256 = hex.EncodeToString(refSum[:])
	}
	if len(req.RefAudioBytes) > 0 {
		audSum := sha256.Sum256(req.RefAudioBytes)
		digests.RefAudioSHA256 = hex.EncodeToString(audSum[:])
	}
	return ComputeCacheKeyWithDigests(req, digests)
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

// StoreReader atomically streams loop.mp4 from r and writes meta.json into BaseDir/<key>/ using
// os.OpenRoot confinement, then evicts oldest entries if total cache size exceeds MaxBytes.
func (c *Cache) StoreReader(key string, r io.Reader, meta CacheMetadata) (string, error) {
	if c == nil {
		return "", errors.New("loop cache is nil")
	}
	if !isValidCacheKey(key) {
		return "", fmt.Errorf("invalid loop cache key %q", key)
	}
	if r == nil {
		return "", errors.New("cannot cache nil loop video reader")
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

	tmpRel := filepath.Join(key, fmt.Sprintf("loop.%d.tmp", atomicTmpSeq.Add(1)))
	f, err := root.OpenFile(tmpRel, os.O_CREATE|os.O_WRONLY|os.O_TRUNC, 0o600)
	if err != nil {
		return "", fmt.Errorf("create temp cached loop.mp4: %w", err)
	}
	written, copyErr := io.Copy(f, r)
	closeErr := f.Close()
	if copyErr != nil {
		_ = root.Remove(tmpRel)
		return "", fmt.Errorf("stream cached loop.mp4: %w", copyErr)
	}
	if closeErr != nil {
		_ = root.Remove(tmpRel)
		return "", fmt.Errorf("close cached loop.mp4: %w", closeErr)
	}
	if written == 0 {
		_ = root.Remove(tmpRel)
		return "", errors.New("cannot cache empty loop video")
	}
	if err := root.Rename(tmpRel, filepath.Join(key, "loop.mp4")); err != nil {
		_ = root.Remove(tmpRel)
		return "", fmt.Errorf("commit cached loop.mp4: %w", err)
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

	maxBytes := c.MaxBytes
	if maxBytes <= 0 {
		maxBytes = DefaultMaxCacheBytes
	}
	evictOldestEntries(root, key, maxBytes)

	return filepath.Join(c.BaseDir, key, "loop.mp4"), nil
}

// StoreFile streams srcPath into BaseDir/<key>/loop.mp4 using os.OpenRoot confinement on both source and cache.
func (c *Cache) StoreFile(key, srcPath string, meta CacheMetadata) (string, error) {
	trimmed := strings.TrimSpace(srcPath)
	if trimmed == "" {
		return "", errors.New("loop source file path is required")
	}
	absSrc, err := filepath.Abs(trimmed)
	if err != nil {
		return "", fmt.Errorf("resolve loop source file: %w", err)
	}
	// #nosec G304 G703 -- absSrc parent is opened via os.OpenRoot and read by literal base filename.
	srcRoot, err := os.OpenRoot(filepath.Dir(absSrc))
	if err != nil {
		return "", fmt.Errorf("open loop source dir: %w", err)
	}
	defer func() { _ = srcRoot.Close() }()
	f, err := srcRoot.Open(filepath.Base(absSrc))
	if err != nil {
		return "", fmt.Errorf("open loop source file: %w", err)
	}
	defer func() { _ = f.Close() }()
	info, err := f.Stat()
	if err != nil {
		return "", fmt.Errorf("stat loop source file: %w", err)
	}
	if info.IsDir() {
		return "", errors.New("loop source path is a directory")
	}
	return c.StoreReader(key, f, meta)
}

// Store writes loop.mp4 and meta.json into BaseDir/<key>/ using os.OpenRoot confinement,
// then evicts oldest entries if total cache size exceeds MaxBytes.
func (c *Cache) Store(key string, mp4Bytes []byte, meta CacheMetadata) (string, error) {
	if len(mp4Bytes) == 0 {
		return "", errors.New("cannot cache empty loop video")
	}
	return c.StoreReader(key, bytes.NewReader(mp4Bytes), meta)
}

type cacheEntryStat struct {
	key     string
	size    int64
	modTime time.Time
}

func evictOldestEntries(root *os.Root, keepKey string, maxBytes int64) {
	if root == nil || maxBytes <= 0 {
		return
	}
	dirFile, err := root.Open(".")
	if err != nil {
		return
	}
	names, err := dirFile.Readdirnames(-1)
	_ = dirFile.Close()
	if err != nil {
		return
	}

	var entries []cacheEntryStat
	var total int64
	for _, name := range names {
		if !isValidCacheKey(name) {
			continue
		}
		var entrySize int64
		var modTime time.Time
		if info, err := root.Stat(filepath.Join(name, "loop.mp4")); err == nil && !info.IsDir() {
			entrySize += info.Size()
			modTime = info.ModTime()
		}
		if info, err := root.Stat(filepath.Join(name, "meta.json")); err == nil && !info.IsDir() {
			entrySize += info.Size()
			if modTime.IsZero() || info.ModTime().After(modTime) {
				modTime = info.ModTime()
			}
		}
		total += entrySize
		entries = append(entries, cacheEntryStat{key: name, size: entrySize, modTime: modTime})
	}
	if total <= maxBytes {
		return
	}
	sort.Slice(entries, func(i, j int) bool {
		return entries[i].modTime.Before(entries[j].modTime)
	})
	for _, e := range entries {
		if total <= maxBytes {
			break
		}
		if e.key == keepKey {
			continue
		}
		_ = root.Remove(filepath.Join(e.key, "loop.mp4"))
		_ = root.Remove(filepath.Join(e.key, "meta.json"))
		_ = root.Remove(e.key)
		total -= e.size
	}
}
