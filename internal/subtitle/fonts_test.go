package subtitle

import (
	"bytes"
	"encoding/binary"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"unicode/utf16"
)

// buildSyntheticSFNT builds a minimal valid SFNT byte slice with a single `name` table
// containing the given (platformID, encodingID, languageID, nameID, text) records.
type testNameRec struct {
	platformID uint16
	encodingID uint16
	languageID uint16
	nameID     uint16
	text       string
}

func buildSyntheticSFNT(t *testing.T, sig uint32, recs []testNameRec) []byte {
	t.Helper()

	var strPool bytes.Buffer
	type encodedRec struct {
		testNameRec
		off uint16
		len uint16
	}
	encoded := make([]encodedRec, 0, len(recs))
	for _, r := range recs {
		off := uint16(strPool.Len())
		if r.platformID == 3 || r.platformID == 0 {
			for _, u := range utf16.Encode([]rune(r.text)) {
				_ = binary.Write(&strPool, binary.BigEndian, u)
			}
		} else {
			strPool.WriteString(r.text)
		}
		encoded = append(encoded, encodedRec{
			testNameRec: r,
			off:         off,
			len:         uint16(strPool.Len()) - off,
		})
	}

	var nameTable bytes.Buffer
	_ = binary.Write(&nameTable, binary.BigEndian, uint16(0))                 // format
	_ = binary.Write(&nameTable, binary.BigEndian, uint16(len(encoded)))      // count
	_ = binary.Write(&nameTable, binary.BigEndian, uint16(6+len(encoded)*12)) // stringOffset
	for _, r := range encoded {
		_ = binary.Write(&nameTable, binary.BigEndian, r.platformID)
		_ = binary.Write(&nameTable, binary.BigEndian, r.encodingID)
		_ = binary.Write(&nameTable, binary.BigEndian, r.languageID)
		_ = binary.Write(&nameTable, binary.BigEndian, r.nameID)
		_ = binary.Write(&nameTable, binary.BigEndian, r.len)
		_ = binary.Write(&nameTable, binary.BigEndian, r.off)
	}
	nameTable.Write(strPool.Bytes())

	var out bytes.Buffer
	// Offset table (12 bytes) + 1 table record (16 bytes) = 28 bytes
	_ = binary.Write(&out, binary.BigEndian, sig)
	_ = binary.Write(&out, binary.BigEndian, uint16(1)) // numTables
	_ = binary.Write(&out, binary.BigEndian, uint16(16))
	_ = binary.Write(&out, binary.BigEndian, uint16(0))
	_ = binary.Write(&out, binary.BigEndian, uint16(0))

	_ = binary.Write(&out, binary.BigEndian, sfntTagName)
	_ = binary.Write(&out, binary.BigEndian, uint32(0)) // checksum
	_ = binary.Write(&out, binary.BigEndian, uint32(28))
	_ = binary.Write(&out, binary.BigEndian, uint32(nameTable.Len()))
	out.Write(nameTable.Bytes())
	return out.Bytes()
}

func TestBundledFontsParseAndMatchMetadata(t *testing.T) {
	bundled := BundledFonts()
	if len(bundled) != 6 {
		t.Fatalf("expected 6 bundled fonts, got %d", len(bundled))
	}
	for _, info := range bundled {
		data, mime, ok := BundledFontBytes(info.File)
		if !ok {
			t.Fatalf("BundledFontBytes(%q) returned ok=false", info.File)
		}
		if mime != "font/ttf" {
			t.Fatalf("BundledFontBytes(%q) mime = %q, want font/ttf", info.File, mime)
		}
		fams, err := ParseFontFamilies(bytes.NewReader(data), int64(len(data)))
		if err != nil {
			t.Fatalf("ParseFontFamilies(%q) error = %v", info.File, err)
		}
		if !slices.Contains(fams, info.Family) {
			t.Fatalf("bundled font %q parsed families %v, expected %q", info.File, fams, info.Family)
		}
	}
}

func TestBundledFontBytesRejectsTraversalAndUnknown(t *testing.T) {
	badInputs := []string{
		"",
		"OFL.txt",
		"../subtitles.go",
		"fonts/Inter.ttf",
		"Inter.ttf/../../etc/passwd",
		"NonExistent.ttf",
	}
	for _, in := range badInputs {
		if data, mime, ok := BundledFontBytes(in); ok || data != nil || mime != "" {
			t.Fatalf("BundledFontBytes(%q) = (%d bytes, %q, %v), want reject", in, len(data), mime, ok)
		}
	}
}

func TestMaterializeBundledFonts(t *testing.T) {
	tmp := t.TempDir()
	dir, err := MaterializeBundledFonts(tmp)
	if err != nil {
		t.Fatalf("MaterializeBundledFonts error: %v", err)
	}
	if dir != filepath.Join(tmp, "fonts") {
		t.Fatalf("unexpected fonts dir %q", dir)
	}
	for _, info := range BundledFonts() {
		st, err := os.Stat(filepath.Join(dir, info.File))
		if err != nil {
			t.Fatalf("expected materialized font %q: %v", info.File, err)
		}
		if st.Size() == 0 {
			t.Fatalf("materialized font %q is empty", info.File)
		}
	}
}

func TestParseFontFamiliesPreferTypographicAndTTC(t *testing.T) {
	// Single font with both nameID=1 and nameID=16; nameID=16 must win.
	sfnt1 := buildSyntheticSFNT(t, sfntTagTrueType, []testNameRec{
		{platformID: 3, encodingID: 1, languageID: 0x0409, nameID: 1, text: "Acme Sans Light"},
		{platformID: 3, encodingID: 1, languageID: 0x0409, nameID: 16, text: "Acme Sans"},
	})
	fams, err := ParseFontFamilies(bytes.NewReader(sfnt1), int64(len(sfnt1)))
	if err != nil {
		t.Fatalf("ParseFontFamilies single error: %v", err)
	}
	if !slices.Equal(fams, []string{"Acme Sans"}) {
		t.Fatalf("got %v, want [Acme Sans]", fams)
	}

	// Mac Roman fallback + hidden "." font filtering
	sfntHidden := buildSyntheticSFNT(t, sfntTagOTTO, []testNameRec{
		{platformID: 1, encodingID: 0, languageID: 0, nameID: 1, text: ".SF NS"},
	})
	if _, err := ParseFontFamilies(bytes.NewReader(sfntHidden), int64(len(sfntHidden))); err == nil {
		t.Fatal("expected error for hidden dot-prefixed font family")
	}

	// Build a minimal 2-face TTC containing "Alpha Mono" and "Beta Serif"
	face1 := buildSyntheticSFNT(t, sfntTagTrueType, []testNameRec{
		{platformID: 3, encodingID: 1, languageID: 0x0409, nameID: 1, text: "Alpha Mono"},
	})
	face2 := buildSyntheticSFNT(t, sfntTagTrueType, []testNameRec{
		{platformID: 1, encodingID: 0, languageID: 0, nameID: 1, text: "Beta Serif"},
	})
	// Rebase name table offsets inside TTC faces (SFNT table offsets in TTC are from file start)
	ttcHeaderSize := uint32(12 + 2*4) // 20 bytes
	face1Off := ttcHeaderSize
	face2Off := face1Off + uint32(len(face1))
	binary.BigEndian.PutUint32(face1[20:24], face1Off+28)
	binary.BigEndian.PutUint32(face2[20:24], face2Off+28)

	var ttc bytes.Buffer
	_ = binary.Write(&ttc, binary.BigEndian, sfntTagTTCF)
	_ = binary.Write(&ttc, binary.BigEndian, uint32(0x00010000))
	_ = binary.Write(&ttc, binary.BigEndian, uint32(2))
	_ = binary.Write(&ttc, binary.BigEndian, face1Off)
	_ = binary.Write(&ttc, binary.BigEndian, face2Off)
	ttc.Write(face1)
	ttc.Write(face2)

	ttcFams, err := ParseFontFamilies(bytes.NewReader(ttc.Bytes()), int64(ttc.Len()))
	if err != nil {
		t.Fatalf("ParseFontFamilies TTC error: %v", err)
	}
	if !slices.Equal(ttcFams, []string{"Alpha Mono", "Beta Serif"}) {
		t.Fatalf("TTC got %v, want [Alpha Mono Beta Serif]", ttcFams)
	}
}

func TestParseFontFamiliesMalformed(t *testing.T) {
	cases := [][]byte{
		{},
		[]byte("not a font"),
		bytes.Repeat([]byte{0x00}, 20),
	}
	for i, data := range cases {
		if _, err := ParseFontFamilies(bytes.NewReader(data), int64(len(data))); err == nil {
			t.Fatalf("case %d: expected error for malformed font", i)
		}
	}
}

func TestDiscoverSystemFontsDedupesExcludesBundledAndSorts(t *testing.T) {
	dir := t.TempDir()
	sub := filepath.Join(dir, "nested")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}

	writeFont := func(path, family string) {
		t.Helper()
		b := buildSyntheticSFNT(t, sfntTagTrueType, []testNameRec{
			{platformID: 3, encodingID: 1, languageID: 0x0409, nameID: 1, text: family},
		})
		if err := os.WriteFile(path, b, 0o600); err != nil {
			t.Fatal(err)
		}
	}

	writeFont(filepath.Join(dir, "z.ttf"), "Zebra Sans")
	writeFont(filepath.Join(sub, "a1.otf"), "alpha serif")
	writeFont(filepath.Join(sub, "a2.ttf"), "Alpha Serif") // duplicate case-insensitive
	writeFont(filepath.Join(dir, "inter.ttf"), "Inter")    // bundled — must be excluded from System
	if err := os.WriteFile(filepath.Join(dir, "corrupt.ttf"), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "notes.txt"), []byte("ignore"), 0o600); err != nil {
		t.Fatal(err)
	}

	got := DiscoverSystemFonts("linux", dir)
	if len(got) != 2 {
		t.Fatalf("got %v, want 2 families", got)
	}
	if !strings.EqualFold(got[0], "Alpha Serif") || got[1] != "Zebra Sans" {
		t.Fatalf("got %v, want [alpha serif/Alpha Serif, Zebra Sans]", got)
	}
}

func TestDefaultSystemFontDirs(t *testing.T) {
	t.Setenv("WINDIR", `D:\Win`)
	t.Setenv("LOCALAPPDATA", `D:\Users\me\AppData\Local`)
	winDirs := DefaultSystemFontDirs("windows")
	if len(winDirs) != 2 || !strings.Contains(winDirs[0], "Fonts") || !strings.Contains(winDirs[1], "Fonts") {
		t.Fatalf("unexpected windows dirs: %v", winDirs)
	}
	macDirs := DefaultSystemFontDirs("darwin")
	if len(macDirs) < 2 || macDirs[0] != "/System/Library/Fonts" {
		t.Fatalf("unexpected darwin dirs: %v", macDirs)
	}
	linDirs := DefaultSystemFontDirs("linux")
	if len(linDirs) < 2 || linDirs[0] != "/usr/share/fonts" {
		t.Fatalf("unexpected linux dirs: %v", linDirs)
	}
}
