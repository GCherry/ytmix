package ui

import (
	"net/http"

	"github.com/GCherry/ytmix/internal/subtitle"
)

type bundledFontDTO struct {
	Family   string `json:"family"`
	Category string `json:"category"`
	File     string `json:"file"`
	URL      string `json:"url"`
}

type fontsResponse struct {
	DefaultFont string           `json:"defaultFont"`
	Bundled     []bundledFontDTO `json:"bundled"`
	System      []string         `json:"system"`
}

func (s *Server) listFonts() subtitle.FontCatalog {
	s.fontsOnce.Do(func() {
		lister := s.cfg.FontLister
		if lister == nil {
			lister = subtitle.ListFonts
		}
		s.cachedFonts = lister(s.cfg.GOOS)
	})
	return s.cachedFonts
}

func (s *Server) handleFontsList(w http.ResponseWriter, _ *http.Request) {
	cat := s.listFonts()
	bundled := make([]bundledFontDTO, len(cat.Bundled))
	for i, f := range cat.Bundled {
		bundled[i] = bundledFontDTO{
			Family:   f.Family,
			Category: f.Category,
			File:     f.File,
			URL:      "/api/fonts/bundled/" + f.File,
		}
	}
	system := cat.System
	if system == nil {
		system = []string{}
	}
	defaultFont := cat.DefaultFont
	if defaultFont == "" {
		defaultFont = subtitle.DefaultFontName
	}
	writeJSON(w, http.StatusOK, fontsResponse{
		DefaultFont: defaultFont,
		Bundled:     bundled,
		System:      system,
	})
}

func (s *Server) handleBundledFontFile(w http.ResponseWriter, r *http.Request) {
	file := r.PathValue("file")
	data, mimeType, ok := subtitle.BundledFontBytes(file)
	if !ok {
		writeError(w, http.StatusNotFound, "bundled font not found")
		return
	}
	w.Header().Set("Content-Type", mimeType)
	w.Header().Set("Cache-Control", "public, max-age=86400")
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write(data) // #nosec G705 -- static allowlisted font/ttf bytes from embed.FS with X-Content-Type-Options: nosniff
}
