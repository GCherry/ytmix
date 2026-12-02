package subtitle

import (
	"encoding/binary"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"unicode/utf16"
)

const (
	maxFontFileSize    int64  = 64 << 20 // 64 MiB safety cap
	maxTTCFaces        uint32 = 256
	maxSFNTTables      uint16 = 256
	maxNameTableBytes  uint32 = 1 << 20 // 1 MiB safety cap
	maxNameRecordCount uint16 = 4096

	sfntTagTrueType uint32 = 0x00010000
	sfntTagOTTO     uint32 = 0x4F54544F // "OTTO"
	sfntTagTrue     uint32 = 0x74727565 // "true"
	sfntTagTTCF     uint32 = 0x74746366 // "ttcf"
	sfntTagName     uint32 = 0x6E616D65 // "name"

	nameIDFamily            uint16 = 1
	nameIDTypographicFamily uint16 = 16
)

// ParseFontFileFamilies extracts unique font family names from a .ttf, .otf, or .ttc file
// using pure-Go SFNT/TrueType name table parsing (zero CGo, bounded seeks).
func ParseFontFileFamilies(path string) ([]string, error) {
	f, err := os.Open(path) // #nosec G304 G703 -- caller enumerates trusted OS or test font directories
	if err != nil {
		return nil, err
	}
	defer func() { _ = f.Close() }()

	info, err := f.Stat()
	if err != nil {
		return nil, err
	}
	if info.Size() <= 12 || info.Size() > maxFontFileSize {
		return nil, fmt.Errorf("font file %q size %d out of bounds", path, info.Size())
	}
	return ParseFontFamilies(f, info.Size())
}

// ParseFontFamilies parses one or more font family names from an SFNT/OpenType/TTC stream.
func ParseFontFamilies(r io.ReadSeeker, size int64) ([]string, error) {
	if size <= 12 || size > maxFontFileSize {
		return nil, errors.New("font stream size out of bounds")
	}
	if _, err := r.Seek(0, io.SeekStart); err != nil {
		return nil, err
	}

	var header [12]byte
	if _, err := io.ReadFull(r, header[:]); err != nil {
		return nil, err
	}
	tag := binary.BigEndian.Uint32(header[0:4])

	var offsets []int64
	switch tag {
	case sfntTagTrueType, sfntTagOTTO, sfntTagTrue:
		offsets = []int64{0}
	case sfntTagTTCF:
		numFonts := binary.BigEndian.Uint32(header[8:12])
		if numFonts == 0 || numFonts > maxTTCFaces {
			return nil, fmt.Errorf("invalid TTC face count %d", numFonts)
		}
		rawOffsets := make([]byte, int(numFonts)*4)
		if _, err := io.ReadFull(r, rawOffsets); err != nil {
			return nil, err
		}
		offsets = make([]int64, 0, numFonts)
		for i := range int(numFonts) {
			off := int64(binary.BigEndian.Uint32(rawOffsets[i*4 : i*4+4]))
			if off >= 0 && off+12 <= size {
				offsets = append(offsets, off)
			}
		}
	default:
		return nil, fmt.Errorf("unsupported SFNT signature 0x%08x", tag)
	}

	seen := make(map[string]struct{}, len(offsets))
	families := make([]string, 0, len(offsets))
	for _, off := range offsets {
		fam, err := parseSFNTFamilyAt(r, off, size)
		if err != nil || fam == "" {
			continue
		}
		key := strings.ToLower(fam)
		if _, dup := seen[key]; dup {
			continue
		}
		seen[key] = struct{}{}
		families = append(families, fam)
	}
	if len(families) == 0 {
		return nil, errors.New("no font family name found in SFNT name table")
	}
	return families, nil
}

func parseSFNTFamilyAt(r io.ReadSeeker, faceOffset, fileSize int64) (string, error) {
	if _, err := r.Seek(faceOffset, io.SeekStart); err != nil {
		return "", err
	}
	var offsetTable [12]byte
	if _, err := io.ReadFull(r, offsetTable[:]); err != nil {
		return "", err
	}
	sig := binary.BigEndian.Uint32(offsetTable[0:4])
	if sig != sfntTagTrueType && sig != sfntTagOTTO && sig != sfntTagTrue {
		return "", errors.New("invalid SFNT face signature")
	}
	numTables := binary.BigEndian.Uint16(offsetTable[4:6])
	if numTables == 0 || numTables > maxSFNTTables {
		return "", errors.New("invalid SFNT table count")
	}

	dirBytes := make([]byte, int(numTables)*16)
	if _, err := io.ReadFull(r, dirBytes); err != nil {
		return "", err
	}

	var nameOffset, nameLength uint32
	found := false
	for i := range int(numTables) {
		rec := dirBytes[i*16 : i*16+16]
		if binary.BigEndian.Uint32(rec[0:4]) == sfntTagName {
			nameOffset = binary.BigEndian.Uint32(rec[8:12])
			nameLength = binary.BigEndian.Uint32(rec[12:16])
			found = true
			break
		}
	}
	if !found || nameLength < 6 || nameLength > maxNameTableBytes {
		return "", errors.New("missing or out-of-bounds name table")
	}
	if int64(nameOffset)+int64(nameLength) > fileSize {
		return "", errors.New("name table exceeds file size")
	}

	if _, err := r.Seek(int64(nameOffset), io.SeekStart); err != nil {
		return "", err
	}
	nameBuf := make([]byte, nameLength)
	if _, err := io.ReadFull(r, nameBuf); err != nil {
		return "", err
	}
	return extractFamilyFromNameTable(nameBuf), nil
}

func extractFamilyFromNameTable(buf []byte) string {
	if len(buf) < 6 {
		return ""
	}
	count := binary.BigEndian.Uint16(buf[2:4])
	stringOffset := int(binary.BigEndian.Uint16(buf[4:6]))
	if count == 0 || count > maxNameRecordCount || stringOffset > len(buf) {
		return ""
	}
	if 6+int(count)*12 > len(buf) {
		return ""
	}

	var bestTypo, bestFam string
	bestTypoScore, bestFamScore := -1, -1

	for i := range int(count) {
		rec := buf[6+i*12 : 6+(i+1)*12]
		platformID := binary.BigEndian.Uint16(rec[0:2])
		encodingID := binary.BigEndian.Uint16(rec[2:4])
		languageID := binary.BigEndian.Uint16(rec[4:6])
		nameID := binary.BigEndian.Uint16(rec[6:8])
		length := int(binary.BigEndian.Uint16(rec[8:10]))
		offset := int(binary.BigEndian.Uint16(rec[10:12]))

		if nameID != nameIDFamily && nameID != nameIDTypographicFamily {
			continue
		}
		start := stringOffset + offset
		end := start + length
		if start < stringOffset || end > len(buf) || length == 0 {
			continue
		}

		decoded, score := decodeNameRecord(platformID, encodingID, languageID, buf[start:end])
		if decoded == "" || score < 0 {
			continue
		}
		switch nameID {
		case nameIDTypographicFamily:
			if score > bestTypoScore {
				bestTypoScore = score
				bestTypo = decoded
			}
		case nameIDFamily:
			if score > bestFamScore {
				bestFamScore = score
				bestFam = decoded
			}
		}
	}

	if bestTypo != "" {
		return bestTypo
	}
	return bestFam
}

func decodeNameRecord(platformID, encodingID, languageID uint16, raw []byte) (string, int) {
	switch platformID {
	case 3: // Windows
		if encodingID != 1 && encodingID != 10 {
			return "", -1
		}
		s := cleanParsedFontName(decodeUTF16BE(raw))
		if s == "" {
			return "", -1
		}
		if languageID == 0x0409 {
			return s, 100
		}
		return s, 80
	case 0: // Unicode
		s := cleanParsedFontName(decodeUTF16BE(raw))
		if s == "" {
			return "", -1
		}
		return s, 70
	case 1: // Macintosh
		if encodingID != 0 {
			return "", -1
		}
		s := cleanParsedFontName(decodeMacRomanASCII(raw))
		if s == "" {
			return "", -1
		}
		if languageID == 0 {
			return s, 60
		}
		return s, 40
	default:
		return "", -1
	}
}

func decodeUTF16BE(raw []byte) string {
	n := len(raw) / 2
	if n == 0 {
		return ""
	}
	u16 := make([]uint16, n)
	for i := range n {
		u16[i] = binary.BigEndian.Uint16(raw[i*2 : i*2+2])
	}
	return string(utf16.Decode(u16))
}

func decodeMacRomanASCII(raw []byte) string {
	var b strings.Builder
	b.Grow(len(raw))
	for _, ch := range raw {
		if ch >= 0x20 && ch <= 0x7E {
			b.WriteByte(ch)
		}
	}
	return b.String()
}

func cleanParsedFontName(s string) string {
	s = strings.ReplaceAll(s, "\x00", "")
	s = strings.TrimSpace(fontNameSanitizer.Replace(s))
	if s == "" {
		return ""
	}
	// Reject internal hidden system fonts (e.g., macOS ".SF NS", ".AppleSystemUIFont").
	if strings.HasPrefix(s, ".") {
		return ""
	}
	return s
}
