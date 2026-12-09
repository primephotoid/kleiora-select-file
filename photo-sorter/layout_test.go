package main

import (
	"encoding/binary"
	"os"
	"path/filepath"
	"testing"
)

func TestLayoutLoadAndExport300DPI(t *testing.T) {
	srcDir := t.TempDir()
	outDir := t.TempDir()

	if err := os.WriteFile(filepath.Join(srcDir, "P1.JPG"), makeTestJPEG(t, 600, 400, true, 160), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(srcDir, "P2.JPG"), makeTestJPEG(t, 400, 600, true, 120), 0o644); err != nil {
		t.Fatal(err)
	}

	store := NewLayoutStore()
	items, err := store.LoadFromFolder(srcDir, false)
	if err != nil {
		t.Fatalf("LoadFromFolder failed: %v", err)
	}
	if len(items) != 2 {
		t.Fatalf("expected 2 loaded photos, got %d", len(items))
	}

	targetDir, err := store.ExportPagesWithProgress(nil, LayoutExportRequest{
		OutputDir:  outDir,
		FolderName: "ALBUM - Layout Test",
		WidthPx:    1200,
		HeightPx:   900,
		DPI:        300,
		BgColor:    "#ffffff",
		Pages: []LayoutPage{
			{
				Slots: []LayoutSlot{
					{X: 4, Y: 6, W: 44, H: 88, PhotoID: items[0].ID},
					{X: 52, Y: 6, W: 44, H: 88, PhotoID: items[1].ID},
				},
			},
		},
	}, nil)
	if err != nil {
		t.Fatalf("ExportPagesWithProgress failed: %v", err)
	}

	pagePath := filepath.Join(targetDir, "Page_01.jpg")
	data, err := os.ReadFile(pagePath)
	if err != nil {
		t.Fatalf("expected Page_01.jpg to exist: %v", err)
	}
	// Verify JFIF APP0 DPI = 300
	if len(data) < 18 || data[2] != 0xFF || data[3] != 0xE0 || string(data[6:11]) != "JFIF\x00" {
		t.Fatalf("expected valid JFIF APP0 header")
	}
	xDPI := binary.BigEndian.Uint16(data[14:16])
	yDPI := binary.BigEndian.Uint16(data[16:18])
	if xDPI != 300 || yDPI != 300 {
		t.Fatalf("expected 300x300 DPI in JFIF header, got %dx%d", xDPI, yDPI)
	}
}
