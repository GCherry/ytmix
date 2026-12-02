package subtitle

import (
	"embed"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"slices"
	"strings"
)

//go:embed fonts/*.ttf fonts/OFL.txt
var bundledFontsFS embed.FS

// DefaultFontName is the fallback Title Overlay font family when none is specified.
const DefaultFontName = "Arial"

const (
	maxFontWalkDepth = 8
	maxFontWalkFiles = 8192
)

// FontInfo describes a bundled or system font available for Title Overlays.
type FontInfo struct {
	Family   string `json:"family"`
	Category string `json:"category,omitempty"`
	File     string `json:"file,omitempty"`
	Bundled  bool   `json:"bundled"`
}

// FontCatalog groups bundled open-licensed fonts and detected host system fonts.
type FontCatalog struct {
	DefaultFont string     `json:"defaultFont"`
	Bundled     []FontInfo `json:"bundled"`
	System      []string   `json:"system"`
}

var bundledFontRegistry = []FontInfo{
	{Family: "Inter", Category: "Modern Sans", File: "Inter.ttf", Bundled: true},
	{Family: "Playfair Display", Category: "Editorial Serif", File: "PlayfairDisplay.ttf", Bundled: true},
	{Family: "Oswald", Category: "Condensed Display", File: "Oswald.ttf", Bundled: true},
	{Family: "JetBrains Mono", Category: "Monospace", File: "JetBrainsMono.ttf", Bundled: true},
	{Family: "Space Grotesk", Category: "Lo-Fi Geometric", File: "SpaceGrotesk.ttf", Bundled: true},
	{Family: "Cinzel", Category: "Cinematic Serif", File: "Cinzel.ttf", Bundled: true},
}

var bundledFontByFile = func() map[string]FontInfo {
	m := make(map[string]FontInfo, len(bundledFontRegistry))
	for _, f := range bundledFontRegistry {
		m[f.File] = f
	}
	return m
}()

var bundledFamilySet = func() map[string]struct{} {
	m := make(map[string]struct{}, len(bundledFontRegistry))
	for _, f := range bundledFontRegistry {
		m[strings.ToLower(f.Family)] = struct{}{}
	}
	return m
}()

// BundledFonts returns a defensive copy of the curated SIL OFL 1.1 fonts embedded in ytmix.
func BundledFonts() []FontInfo {
	out := make([]FontInfo, len(bundledFontRegistry))
	copy(out, bundledFontRegistry)
	return out
}

// BundledFontBytes returns the raw bytes and MIME type for an allowlisted bundled font file.
// Any unknown filename or path traversal attempt returns (nil, "", false).
func BundledFontBytes(file string) ([]byte, string, bool) {
	info, ok := bundledFontByFile[file]
	if !ok {
		return nil, "", false
	}
	data, err := bundledFontsFS.ReadFile("fonts/" + info.File)
	if err != nil {
		return nil, "", false
	}
	return data, "font/ttf", true
}

// MaterializeBundledFonts writes all embedded SIL OFL font files into filepath.Join(baseDir, "fonts")
// so FFmpeg's libass subtitles= filter can load them via fontsdir=.
func MaterializeBundledFonts(baseDir string) (string, error) {
	fontsDir := filepath.Join(baseDir, "fonts")
	if err := os.MkdirAll(fontsDir, 0o700); err != nil {
		return "", fmt.Errorf("create bundled fonts dir %q: %w", fontsDir, err)
	}
	for _, info := range bundledFontRegistry {
		data, err := bundledFontsFS.ReadFile("fonts/" + info.File)
		if err != nil {
			return "", fmt.Errorf("read embedded font %q: %w", info.File, err)
		}
		dst := filepath.Join(fontsDir, info.File)
		if err := os.WriteFile(dst, data, 0o600); err != nil {
			return "", fmt.Errorf("write bundled font %q: %w", dst, err)
		}
	}
	return fontsDir, nil
}

// DefaultSystemFontDirs returns the standard OS font search directories for goos.
func DefaultSystemFontDirs(goos string) []string {
	home, _ := os.UserHomeDir()
	switch goos {
	case "windows":
		windir := strings.TrimSpace(os.Getenv("WINDIR"))
		if windir == "" {
			windir = `C:\Windows`
		}
		dirs := []string{filepath.Join(windir, "Fonts")}
		if localAppData := strings.TrimSpace(os.Getenv("LOCALAPPDATA")); localAppData != "" {
			dirs = append(dirs, filepath.Join(localAppData, "Microsoft", "Windows", "Fonts"))
		}
		return dirs
	case "darwin":
		dirs := []string{"/System/Library/Fonts", "/Library/Fonts"}
		if home != "" {
			dirs = append(dirs, filepath.Join(home, "Library", "Fonts"))
		}
		return dirs
	default: // linux and other unix-like systems
		dirs := []string{"/usr/share/fonts", "/usr/local/share/fonts"}
		if xdg := strings.TrimSpace(os.Getenv("XDG_DATA_HOME")); xdg != "" {
			dirs = append(dirs, filepath.Join(xdg, "fonts"))
		}
		if home != "" {
			dirs = append(dirs,
				filepath.Join(home, ".local", "share", "fonts"),
				filepath.Join(home, ".fonts"),
			)
		}
		return dirs
	}
}

// DiscoverSystemFonts scans host font directories (or overrideDirs when provided) in pure Go,
// returning deduplicated, alphabetically sorted system font family names excluding bundled families.
func DiscoverSystemFonts(goos string, overrideDirs ...string) []string {
	dirs := overrideDirs
	if len(dirs) == 0 {
		dirs = DefaultSystemFontDirs(goos)
	}

	seen := make(map[string]struct{}, 128)
	families := make([]string, 0, 128)
	filesScanned := 0

	for _, root := range dirs {
		if strings.TrimSpace(root) == "" {
			continue
		}
		cleanRoot := filepath.Clean(root)
		info, err := os.Stat(cleanRoot) // #nosec G703 -- standard OS font directory enumeration
		if err != nil || !info.IsDir() {
			continue
		}
		rootDepth := pathDepth(cleanRoot)

		_ = filepath.WalkDir(cleanRoot, func(path string, d fs.DirEntry, walkErr error) error {
			if walkErr != nil {
				return nil
			}
			if filesScanned >= maxFontWalkFiles {
				return fs.SkipAll
			}
			if d.IsDir() {
				if path != cleanRoot && pathDepth(path)-rootDepth > maxFontWalkDepth {
					return fs.SkipDir
				}
				return nil
			}
			// Skip symlinks to avoid cycles; regular font files only.
			if d.Type()&os.ModeSymlink != 0 {
				return nil
			}
			ext := strings.ToLower(filepath.Ext(d.Name()))
			if ext != ".ttf" && ext != ".otf" && ext != ".ttc" {
				return nil
			}
			filesScanned++

			parsed, err := ParseFontFileFamilies(path)
			if err != nil {
				return nil
			}
			for _, fam := range parsed {
				key := strings.ToLower(fam)
				if _, isBundled := bundledFamilySet[key]; isBundled {
					continue
				}
				if _, dup := seen[key]; dup {
					continue
				}
				seen[key] = struct{}{}
				families = append(families, fam)
			}
			return nil
		})
	}

	slices.SortFunc(families, func(a, b string) int {
		if c := strings.Compare(strings.ToLower(a), strings.ToLower(b)); c != 0 {
			return c
		}
		return strings.Compare(a, b)
	})
	return families
}

// ListFonts returns the complete FontCatalog (bundled + host system fonts) for goos.
func ListFonts(goos string) FontCatalog {
	return FontCatalog{
		DefaultFont: DefaultFontName,
		Bundled:     BundledFonts(),
		System:      DiscoverSystemFonts(goos),
	}
}

func pathDepth(p string) int {
	return strings.Count(filepath.ToSlash(filepath.Clean(p)), "/")
}
