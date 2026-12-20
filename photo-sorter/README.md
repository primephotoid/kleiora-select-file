# Kleiora Flow v1.10

Aplikasi desktop 100% offline untuk alur kerja fotografer:
- **Client Select**: Sortir foto RAW/JPG berdasarkan daftar nama file pilihan klien.
- **Album Select**: Tinjau & sortir kualitas foto untuk cetak album (12 kriteria toggle ON/OFF, dukungan semua merek kamera RAW & JPG, Face-Priority Exposure untuk strobist, deteksi mata tertutup/senyum/duplicate 100% offline).
- **Album Layout**: Susun halaman album siap cetak (300 DPI JPG) dengan satuan ala Photoshop (`cm / mm / in / px / pt / pc`), penempatan foto bebas dengan Magnetic Snap + Smart Guides, simpan template custom permanen, Photo Tray, serta menu `File` + keyboard shortcuts.
- **Watermark**: Pasang logo teratai Kleiora + teks (`kleiora.grads`) di Tengah Bawah (atau 8 posisi lain + mode Tile berulang) ke banyak foto RAW/JPG sekaligus dengan Live Preview, warna Putih/Emas/Hitam, opsi resize (`Original` / `2048px` / `1600px` / `1200px`), dan support logo PNG custom.
- **Photo Frame**: Pasang frame PNG transparan (Portrait & Landscape otomatis sesuai orientasi foto) ke banyak foto sekaligus siap cetak (`4R–12R`, `A4`, `Custom inch` @ 300 DPI), default fit **Utuh** agar bingkai tidak terpotong, penyesuaian **Foto & Bingkai**, **Putar 90° & Luruskan Foto (-45°..+45°)** langsung lewat kursor (tanpa tombol modifier), atur cahaya (**Exposure**, **Contrast**, **Shadows**), simpan/buka project `.kframe`, serta menu **File** adaptif untuk seluruh modul.

## Cara Pakai
1. Klik 2x ikon **Kleiora Flow** di Desktop (atau `c:\web-form\photo-sorter\KleioraFlow.exe`).
2. Pilih modul **Client Select** atau **Album Select** di bar atas.
3. Klik menu **Guide** di pojok kiri atas untuk panduan lengkap fitur & format kamera.

## Build Ulang (Opsional)
```powershell
cd c:\web-form\photo-sorter
go build -ldflags="-H=windowsgui" -o KleioraFlow.exe .
```

## Rencana Berikutnya (Roadmap)
- [ ] Buat Windows Setup Installer (`KleioraFlow-Setup.exe`) menggunakan **Inno Setup** (wizard Next → Install, otomatis masuk Start Menu, Desktop shortcut, dan Installed Apps + Uninstaller).
- [ ] Pisahkan ke repository GitHub khusus `kleiora-flow` + GitHub Releases saat siap rilis publik untuk fotografer global.
- [ ] Pertimbangkan model monetisasi untuk rilis publik:
  - **One-time purchase + License Key** (via Gumroad / Lemon Squeezy / Mayar, aktivasi online 1x lalu tetap bisa offline).
  - **Freemium** (versi gratis dibatasi misal 15–20 foto per sortir; versi Pro unlimited + fitur tambahan).
  - **Microsoft Store** (distribusi resmi Windows tanpa peringatan SmartScreen).
  - **Bundling** dengan web galeri pilihan foto klien Kleiora.
