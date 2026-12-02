package main

import (
	"bytes"
	"context"
	"errors"
	"io"
	"strings"
	"testing"
)

func TestListFontsFlagAndDispatch(t *testing.T) {
	_, opts, err := ParseCLIOptions([]string{"--list-fonts"})
	if err != nil {
		t.Fatalf("ParseCLIOptions(--list-fonts) error: %v", err)
	}
	if !opts.ListFonts {
		t.Fatal("expected opts.ListFonts=true")
	}

	var out, errOut bytes.Buffer
	code := run(context.Background(), []string{"--list-fonts"}, cliDeps{
		stdout: &out,
		stderr: &errOut,
		goos:   "linux",
		printFonts: func(w io.Writer, goos string) error {
			return PrintFonts(w, goos)
		},
	})
	if code != 0 {
		t.Fatalf("run(--list-fonts) code = %d, stderr = %q", code, errOut.String())
	}
	got := out.String()
	for _, want := range []string{"Default Title Overlay font: Arial", "Inter", "Playfair Display", "Oswald", "JetBrains Mono", "Space Grotesk", "Cinzel"} {
		if !strings.Contains(got, want) {
			t.Fatalf("--list-fonts output missing %q:\n%s", want, got)
		}
	}

	// Error path returns exit code 1.
	errOut.Reset()
	code = run(context.Background(), []string{"--list-fonts"}, cliDeps{
		stdout: &out,
		stderr: &errOut,
		printFonts: func(io.Writer, string) error {
			return errors.New("boom")
		},
	})
	if code != 1 || !strings.Contains(errOut.String(), "boom") {
		t.Fatalf("expected exit 1 with boom, got code=%d stderr=%q", code, errOut.String())
	}
}
