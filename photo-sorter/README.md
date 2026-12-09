# Kleiora Select

Aplikasi desktop 100% offline untuk menyortir foto pilihan klien dari pesan bot Telegram dan otomatis membuat folder baru di penyimpanan internal.

## Cara Pakai
1. Klik 2x ikon **Kleiora Select** di Desktop (atau `c:\web-form\photo-sorter\KleioraSelect.exe`).
2. **Copy-paste** pesan dari bot Telegram (atau daftar nama file) ke kotak kiri atas.
3. Klik **Pilih Folder...** untuk memilih Folder Sumber foto di penyimpanan internal Anda.
4. *(Opsional)* Pilih Lokasi Penyimpanan folder baru & ubah nama folder tujuan, lalu pilih **RAW + JPG** / **RAW Only** dan **Copy** / **Cut**.
5. Klik **Sortir & Buat Folder Baru**, lalu klik **Buka Folder di Explorer**.

## Build Ulang (Opsional)
```powershell
cd c:\web-form\photo-sorter
go build -ldflags="-H=windowsgui" -o KleioraSelect.exe .
```

## Rencana Berikutnya (Roadmap)
- [ ] Buat Windows Setup Installer (`KleioraSelect-Setup.exe`) menggunakan **Inno Setup** (wizard Next → Install, otomatis masuk Start Menu, Desktop shortcut, dan Installed Apps + Uninstaller).
- [ ] Pisahkan ke repository GitHub khusus `kleiora-select` + GitHub Releases saat siap rilis publik untuk fotografer global.
- [ ] Pertimbangkan model monetisasi untuk rilis publik:
  - **One-time purchase + License Key** (via Gumroad / Lemon Squeezy / Mayar, aktivasi online 1x lalu tetap bisa offline).
  - **Freemium** (versi gratis dibatasi misal 15–20 foto per sortir; versi Pro unlimited + fitur tambahan).
  - **Microsoft Store** (distribusi resmi Windows tanpa peringatan SmartScreen).
  - **Bundling** dengan web galeri pilihan foto klien Kleiora.


