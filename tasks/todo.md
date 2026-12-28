# Daftar Tugas Backend MyVM

Rancangan dan alasannya: `tasks/plan.md`. Ukuran: S = 1-2 file, M = 3-5 file (tidak termasuk file uji).
Perintah uji: `go test ./...` di `backend/`, `npm run typecheck` dan `npm run build` di `frontend/`.
Setiap tugas selesai jika kriterianya terpenuhi, semua uji lama tetap lolos, dan tidak ada rahasia di kode atau log.

## Tahap 0: Uji asumsi

### [x] 1. Kerangka backend dan VM tiruan (M)
- [x] `backend/` bisa di-build menjadi `hub` dan `agent` untuk linux amd64 dan arm64
- [x] Satu perintah menyalakan dan satu perintah menghapus `myvm-lab-vm1` dan `myvm-lab-vm2`
- [x] Container lain di komputer sama sebelum dan sesudah lab dijalankan
- [x] Lab menolak menyala jika sisa `C:` di bawah 10 GB, dan pemakaian ruang nyatanya dicatat di `plan.md`

Verifikasi: bandingkan daftar container di luar lab sebelum dan sesudah. Bergantung pada: -
File: `backend/go.mod`, `backend/cmd/*/main.go`, `backend/lab/compose.yml`, `backend/lab/lab.sh`

### [x] 2. Proxy Docker dengan daftar izin (M)
- [x] Alamat di luar daftar ditolak, termasuk create, exec, delete, dan variasi penulisan alamat (`//`, `..`, `%2f`, awalan versi)
- [x] Stop pada `cloudflared`, container MyVM, dan database ditolak. Restart agent dan proxy ditolak. Mode Pantau menolak semua perubahan
- [x] Isi environment tidak pernah muncul di jawaban

Verifikasi: uji tabel untuk setiap alamat, lalu percobaan nyata di lab. Bergantung pada: 1
File: `internal/dockerproxy/{rules,proxy,protect}.go`, `internal/docker/types.go`

### [x] 3. Kotak hitam (M)
- [x] Log terakhir, kode keluar, dan status OOM tertangkap untuk: OOM, error, `docker run --rm`, `compose up --force-recreate`, dan `docker stop`
- [x] Alasan mati dibedakan: kehabisan memori, error, selesai normal, dihentikan di luar MyVM
- [x] 50 container berumur di bawah 1 detik: persentase log yang tertangkap dicatat apa adanya

Verifikasi: uji di lab. Bergantung pada: 2
File: `internal/agent/{watch,tail,reason}.go`, `internal/docker/{client,logs}.go`

### Titik periksa A
- [x] Hasil ketiga asumsi dilaporkan dengan angka. Rancangan diubah dulu jika ada yang gagal

## Tahap 1: Pantau

### [x] 4. Hub, database, dan migrasi (M)
- [x] Migrasi berjalan otomatis dan aman dijalankan ulang. Aplikasi memakai akun database tanpa hak mengubah struktur
- [x] Port web dan port agent terpisah, dengan `/healthz` di masing-masing
- [x] Hub berhenti dengan rapi dan menolak menyala jika setelannya tidak lengkap

Bergantung pada: 1. File: `internal/{config,store,hub}/...`, `migrations/`

### [x] 5. Login, sesi, dan perintah admin (M)
- [x] `myvm setup` membuat admin dan menampilkan QR di terminal. `reset-password` dan `reset-username` mengeluarkan semua sesi
- [x] Password salah dan username salah memberi jawaban serta waktu tanggap yang sama. Kode authenticator tidak bisa dipakai dua kali
- [x] Halaman login memakai API asli

Bergantung pada: 4. File: `internal/auth/...`, `cmd/myvm`, `frontend/src/api/{api,http,demo}.ts`, `LoginView.vue`, `stores/prefs.ts`

### [x] 6. Blokir bertingkat dan perangkat tepercaya (S)
- [x] 5 kali gagal: 15 menit, lalu 24 jam, lalu permanen. `myvm unban` membukanya
- [x] `CF-Connecting-IP` diabaikan jika permintaan tidak datang dari proxy yang dipercaya

Bergantung pada: 5. File: `internal/auth/ban.go`, `internal/hub/clientip.go`

### [x] 7. Pendaftaran dan koneksi agent (M)
- [x] Token hanya bisa dipakai sekali dan kedaluwarsa setelah 10 menit. Kredensial bisa dicabut lewat `myvm agent revoke`
- [x] Agent VM-1 terdaftar otomatis. VM-2 terdaftar dari halaman Tambah VM
- [x] Koneksi yang diputus paksa pulih sendiri. VM tampil terputus setelah sekitar 90 detik

Bergantung pada: 3, 5. File: `internal/wire/...`, `internal/hub/agents.go`, `internal/agent/link.go`, `AddVmView.vue`

### Titik periksa B
- [x] Login dan dua VM tiruan terhubung. Hasil uji dilaporkan

### [x] 8. Data langsung di halaman (M)
- [x] CPU, RAM, storage, container, image, dan network sesuai dengan `free`, `df`, dan `docker` di VM yang sama
- [x] Ringkasan, detail VM, dan daftar container memakai data asli dan berubah tanpa memuat ulang halaman
- [x] Data contoh tetap tersedia sebagai mode demo, terpisah dari build produksi
- [x] Kontrak data memuat perlindungan `owner` (label `myvm.protect` dari pemilik VM), dengan kalimat dalam dua bahasa

Bergantung pada: 7. File: `internal/agent/host.go`, `internal/hub/live.go`, `stores/fleet.ts`

### [x] 9. Log dan riwayat mati (M)
- [x] Log langsung dan log container mati tampil, termasuk setelah container dihapus
- [x] Pola rahasia umum disamarkan di agent. Bisa dimatikan per container dengan label
- [x] Kalimat baru untuk "selesai normal" dan "dihentikan di luar MyVM" ada dalam dua bahasa

Bergantung pada: 3, 8. File: `internal/agent/mask.go`, `internal/hub/logs.go`, `ContainerView.vue`, `i18n/*`

### [x] 10. Riwayat CPU dan RAM (M)
- [x] Grafik 1 jam, 24 jam, dan 7 hari memakai data asli, dengan celah saat VM terputus
- [x] Data yang tersimpan di agent selama terputus terisi kembali tanpa ganda
- [x] Data per jam disimpan 90 hari, dengan pilihan grafik 90 hari
- [x] Uji beban 10 VM x 30 container x 30 hari: ukuran database, RAM, dan waktu tanggap dicatat di `tasks/plan.md`

Bergantung pada: 8. File: `internal/store/metrics.go`, `internal/agent/spool.go`, migrasi

### [x] 11. Peringatan, Telegram, dan webhook (M)
- [x] Container mati, VM terputus, dan batas storage/RAM/CPU memicu satu notifikasi, lalu tertutup sendiri saat pulih
- [x] Token disimpan terenkripsi dan tidak pernah dikirim balik ke browser
- [x] Webhook tidak bisa diarahkan ke alamat internal

Bergantung pada: 9, 10. File: `internal/alert/...`, `AlertsView.vue`, `SettingsView.vue`

### [x] 12. Heartbeat, riwayat audit, dan `/metrics` (S)
- [x] Heartbeat terkirim tiap menit hanya jika database dan pemeriksa peringatan sehat
- [x] Login, pendaftaran VM, dan perubahan setelan tercatat. Pembukaan akses dan tindakan menyusul di tugas 14 dan 15, saat fiturnya ada
- [x] `/metrics` mati secara bawaan dan butuh token

Bergantung pada: 11. File: `internal/hub/{audit,metrics}.go`, `internal/alert/heartbeat.go`

### [x] 13. Uji browser otomatis masuk ke proyek (S)
- [x] Alur yang selama ini diuji manual menjadi `npm run e2e` (24 uji), ditambah `npm run e2e:hub` (12 uji) dengan hub asli

Bergantung pada: 12. File: `frontend/e2e/...`

### Titik periksa C
- [x] Skenario utama lolos: container mati, notifikasi terkirim, penyebab dan log terlihat di ukuran HP, tetap ada setelah container dihapus

## Tahap 2: Kontrol

### [x] 14. Kode VM dan izin 30 menit (M)
- [x] Rahasia dibuat agent, QR tampil sekali, dan database hub tidak pernah memuatnya
- [x] Izin berakhir tepat 30 menit di sisi agent. Kode tidak bisa dipakai dua kali. Batas mode ditegakkan agent dan proxy
- [x] `agent new-qr` di VM membatalkan kode lama

Bergantung pada: 7. File: `internal/agent/{access,desk}.go`, `cmd/agent/key.go`, `internal/hub/access.go`, `stores/access.ts`

### [x] 15. Start, stop, dan restart (S)
- [x] Tindakan tanpa izin, dengan izin VM lain, atau dengan izin kedaluwarsa ditolak oleh agent
- [x] Aturan container yang dilindungi berlaku dari halaman sampai proxy, dan semuanya tercatat di audit

Bergantung pada: 2, 14. File: `internal/agent/desk.go`, `internal/hub/access.go`, `ContainerActions.vue`

### Titik periksa D
- [x] Tinjauan keamanan atas login, agent, proxy, dan izin. Temuan penting diperbaiki sebelum lanjut

## Tahap 4: Rilis

### [x] 18. Tiga image (M)
- [x] Frontend, backend, dan agent berjalan tanpa root (kecuali proxy Docker, tanpa capability), sistem file hanya baca. Versi amd64 diuji di lab
- [x] Image arm64 dibuat oleh GitHub Actions dan dijalankan di mesin arm64
- [x] Hanya tunnel dan backend yang satu jaringan dengan frontend, supaya container lain tidak bisa memalsukan `CF-Connecting-IP` dan mengakali blokir per IP
- [x] Program di image agent bernama `agent` dan container-nya `myvm-agent`, karena halaman menampilkan perintah `docker exec -it myvm-agent agent new-qr`
- [x] Header keamanan dan CSP ketat aktif, dan halaman tetap berfungsi

File: `frontend/Dockerfile`, `frontend/nginx/`, `backend/Dockerfile`

### [x] 19. Pemasangan (M)
- [x] VM kosong sampai halaman login dengan paling banyak 5 perintah. Rahasia dibuat otomatis
- [x] Menambah VM kedua cukup dengan satu tempelan perintah

Bergantung pada: 18. File: `backend/deploy/`, perintah `myvm init`, uji `npm run e2e:install`

### [x] 20. GitHub Actions (S)
- [x] Uji berjalan di setiap perubahan. Rilis membangun tiga image untuk amd64 dan arm64 dengan izin seminimal mungkin, dilengkapi SBOM dan provenance
- [x] Action pihak ketiga dikunci ke hash commit

Bergantung pada: 18. File: `.github/workflows/release.yml`

### [x] 21. PWA dan dokumentasi (S)
- [x] MyVM bisa dipasang di layar utama HP. `README`, `SECURITY`, dan `LICENSE` (AGPL-3.0) lengkap

Bergantung pada: 19. File: `frontend/public/*`, `README.md`, `SECURITY.md`, `LICENSE`

### [x] 22. Uji di VM asli (dikerjakan bersama)
- [x] Koneksi lewat Cloudflare Tunnel diputus paksa empat kali. Jumlah putus dan data yang hilang dicatat di `plan.md`
- [ ] Berjalan 24 jam. Dilewati atas keputusan pemilik proyek pada 28 Desember 2026, setelah 19 menit

Bergantung pada: 19

### Titik periksa F
- [ ] Semua kriteria terpenuhi dan siap diumumkan. Yang belum terbukti:
  - [ ] Container mati, pesan Telegram masuk ke HP, dan penyebabnya terlihat tanpa SSH, di VM asli
  - [ ] MyVM dipasang di layar utama HP, dan terminal bisa dipakai dengan keyboard HP
  - [ ] Berjalan 24 jam tanpa data yang hilang

## Ditunda sampai setelah rilis pertama

## Tahap 3: Terminal

### [x] 16. Penerus koneksi SSH (S)
- [x] Agent hanya menyambung ke satu alamat yang ditetapkan di VM, dan hanya dengan izin Terminal
- [x] Koneksi langsung ditutup saat akses dikunci atau waktunya habis
- [x] Diuji dengan firewall aktif di VM. Aturan yang dibutuhkan dicatat (README: port 22 dari jaringan Docker)

Bergantung pada: 14. File: `internal/agent/relay.go`, `internal/hub/relay.go`

### [x] 17. SSH di browser (M)
- [x] Terminal asli berjalan, termasuk `top`, ubah ukuran layar, dan tempel teks. Dicoba di ukuran HP
- [x] Private key tidak muncul di permintaan jaringan, penyimpanan browser, atau log hub
- [x] Sidik jari server yang berubah menghentikan koneksi dan menampilkan peringatan

Bergantung pada: 16. File: `backend/cmd/sshwasm`, `TerminalView.vue`, `UnlockDialog.vue`

### Titik periksa E
- [x] Ketiga mode bekerja di lab dari awal sampai akhir
