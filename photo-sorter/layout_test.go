package main

import (
	"bytes"
	"encoding/base64"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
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

func TestLayoutProjectRoundtripAndTextExport(t *testing.T) {
	srcDir := t.TempDir()
	outDir := t.TempDir()

	p1 := filepath.Join(srcDir, "A1.JPG")
	if err := os.WriteFile(p1, makeTestJPEG(t, 400, 300, true, 180), 0o644); err != nil {
		t.Fatal(err)
	}

	st := NewLayoutStore()
	all, _ := st.AddFiles([]string{p1})
	if len(all) != 1 {
		t.Fatalf("expected 1 photo, got %d", len(all))
	}

	proj := st.ExportProject(LayoutProject{
		WIn:     16,
		HIn:     12,
		DPI:     300,
		Unit:    "cm",
		BgColor: "#141414",
		Pages: []LayoutPage{
			{
				Slots: []LayoutSlot{{X: 10, Y: 10, W: 50, H: 80, PhotoID: all[0].ID, PhotoZoom: 150, PhotoPanX: 25, PhotoPanY: -20, Z: 1}},
				Texts: []LayoutText{{ID: "t1", X: 62, Y: 30, W: 30, H: 20, Text: "Hello", FontFamily: "Georgia", Z: 2}},
			},
		},
	})

	st2 := NewLayoutStore()
	restored := st2.ImportProject(proj)
	if len(restored) != 1 || restored[0].ID != all[0].ID {
		t.Fatalf("expected restored photo ID %s, got %+v", all[0].ID, restored)
	}

	// Build a tiny solid red PNG data URL for text stamp
	stampImg := image.NewNRGBA(image.Rect(0, 0, 20, 20))
	for y := 0; y < 20; y++ {
		for x := 0; x < 20; x++ {
			stampImg.SetNRGBA(x, y, color.NRGBA{R: 255, G: 0, B: 0, A: 255})
		}
	}
	var pngBuf bytes.Buffer
	if err := png.Encode(&pngBuf, stampImg); err != nil {
		t.Fatal(err)
	}
	stampURL := "data:image/png;base64," + base64.StdEncoding.EncodeToString(pngBuf.Bytes())

	targetDir, err := st2.ExportPagesWithProgress(nil, LayoutExportRequest{
		OutputDir:  outDir,
		FolderName: "",
		WidthPx:    400,
		HeightPx:   300,
		DPI:        300,
		BgColor:    "#141414",
		Pages: []LayoutPage{
			{
				Slots: []LayoutSlot{{X: 10, Y: 10, W: 50, H: 80, PhotoID: restored[0].ID, PhotoZoom: 150, PhotoPanX: 25, PhotoPanY: -20, Exposure: 30, Contrast: 15, Shadows: 25, Z: 1}},
				Texts: []LayoutText{{ID: "t1", X: 62, Y: 30, W: 30, H: 20, Text: "Hello", Z: 2, StampPNG: stampURL}},
			},
		},
	}, nil)
	if err != nil {
		t.Fatalf("ExportPagesWithProgress failed: %v", err)
	}
	if targetDir != outDir {
		t.Fatalf("expected direct export to %s without subfolder, got %s", outDir, targetDir)
	}
	if _, err := os.Stat(filepath.Join(targetDir, "Page_01.jpg")); err != nil {
		t.Fatalf("expected Page_01.jpg: %v", err)
	}
}
