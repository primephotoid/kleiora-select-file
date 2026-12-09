package main

import (
	"os"
	"path/filepath"
	"testing"
)

func TestParseSelectionText(t *testing.T) {
	msg := `🖼️ Pilihan Foto Baru Diterima!

Klien: Andi Pratama
Galeri: Wisuda UNHAS
Total Dipilih: 3 foto
Catatan Klien: Haluskan sedikit

Daftar File:
- DSC01002.JPG
- DSC01005.JPG
- DSC01008.JPG
`
	res := ParseSelectionText(msg)
	if res.ClientName != "Andi Pratama" {
		t.Fatalf("expected client name Andi Pratama, got %q", res.ClientName)
	}
	if len(res.Files) != 3 {
		t.Fatalf("expected 3 files, got %d: %v", len(res.Files), res.Files)
	}
	if res.Files[0] != "DSC01002.JPG" || res.Files[2] != "DSC01008.JPG" {
		t.Fatalf("unexpected files: %v", res.Files)
	}
}

func TestSanitizeFolderName(t *testing.T) {
	if got := SanitizeFolderName(`../../EDIT: "Andi"`); got == "" || filepath.Base(got) != got {
		t.Fatalf("unsafe folder name: %q", got)
	}
	if got := SanitizeFolderName("   "); got != "EDIT - Selected" {
		t.Fatalf("unexpected fallback: %q", got)
	}
}

func TestExecuteSortCopyAndSkipExisting(t *testing.T) {
	dir := t.TempDir()
	// Create dummy RAW + JPG files
	files := []string{"DSC01001.ARW", "DSC01002.ARW", "DSC01002.JPG", "DSC01003.JPG"}
	for _, f := range files {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("data-"+f), 0o644); err != nil {
			t.Fatal(err)
		}
	}

	req := SortRequest{
		SourceDir:        dir,
		OutputBaseDir:    dir,
		TargetFolderName: "EDIT - Andi",
		MatchMode:        "base_all",
		ActionMode:       "copy",
		RequestedFiles:   []string{"DSC01002.JPG", "DSC09999.JPG"},
	}

	// Empty OutputBaseDir must be rejected
	if _, err := ExecuteSort(SortRequest{
		SourceDir:        dir,
		TargetFolderName: "EDIT - Andi",
		RequestedFiles:   []string{"DSC01002.JPG"},
	}); err == nil {
		t.Fatalf("expected error when OutputBaseDir is empty")
	}

	resp, err := ExecuteSort(req)
	if err != nil {
		t.Fatalf("ExecuteSort failed: %v", err)
	}
	if len(resp.Processed) != 2 {
		t.Fatalf("expected 2 processed files (ARW+JPG), got %d", len(resp.Processed))
	}
	if len(resp.Missing) != 1 || resp.Missing[0] != "DSC09999.JPG" {
		t.Fatalf("expected 1 missing file DSC09999.JPG, got %v", resp.Missing)
	}

	// Verify original files still exist (copy mode)
	if _, err := os.Stat(filepath.Join(dir, "DSC01002.ARW")); err != nil {
		t.Fatalf("original file should remain intact: %v", err)
	}

	// Running again should skip existing files without overwriting
	resp2, err := ExecuteSort(req)
	if err != nil {
		t.Fatalf("second ExecuteSort failed: %v", err)
	}
	if len(resp2.Processed) != 0 || len(resp2.Skipped) != 2 {
		t.Fatalf("expected 0 processed and 2 skipped, got processed=%d skipped=%d", len(resp2.Processed), len(resp2.Skipped))
	}
}

func TestScanAndMatchRawOnly(t *testing.T) {
	dir := t.TempDir()
	for _, f := range []string{"IMG_001.CR3", "IMG_001.JPG"} {
		if err := os.WriteFile(filepath.Join(dir, f), []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
	}
	preview, err := ScanAndMatch(PreviewRequest{
		SourceDir:        dir,
		TargetFolderName: "EDIT",
		MatchMode:        "base_raw",
		RequestedFiles:   []string{"IMG_001.JPG"},
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(preview.Matched) != 1 || preview.Matched[0].Name != "IMG_001.CR3" {
		t.Fatalf("expected only IMG_001.CR3, got %v", preview.Matched)
	}
}

func TestExecuteSortCustomOutputBaseDir(t *testing.T) {
	srcDir := t.TempDir()
	outBase := t.TempDir()

	if err := os.WriteFile(filepath.Join(srcDir, "DSC001.ARW"), []byte("raw"), 0o644); err != nil {
		t.Fatal(err)
	}

	resp, err := ExecuteSort(SortRequest{
		SourceDir:        srcDir,
		OutputBaseDir:    outBase,
		TargetFolderName: "EDIT - Riski",
		MatchMode:        "base_raw",
		ActionMode:       "copy",
		RequestedFiles:   []string{"DSC001.JPG"},
	})
	if err != nil {
		t.Fatalf("ExecuteSort failed: %v", err)
	}

	expectedPath := filepath.Join(outBase, "EDIT - Riski")
	if resp.TargetPath != expectedPath {
		t.Fatalf("expected target path %q, got %q", expectedPath, resp.TargetPath)
	}
	if _, err := os.Stat(filepath.Join(expectedPath, "DSC001.ARW")); err != nil {
		t.Fatalf("expected copied file in custom output dir: %v", err)
	}
}
