# MyVM

Status: arah disetujui. Desain frontend disetujui 26 Desember 2026. Rencana backend ada di `tasks/plan.md`.

## Problem Statement

Bagaimana caranya agar pemilik satu atau beberapa VM bisa memantau dan mengakses semuanya dengan aman dari satu halaman, lewat HP maupun komputer, tanpa mengekspos IP VM?

**Pengguna:** pemilik VPS atau VM ber-IP privat yang menjalankan Docker dan memasang MyVM di servernya sendiri (open source, self-hosted).

**Berhasil jika:** sebuah container mati, notifikasi masuk, lalu penyebab dan log terakhirnya terlihat dari HP tanpa SSH, bahkan setelah container itu dihapus.

## Recommended Direction

MyVM dipasang di VM-1 dan dibuka lewat Cloudflare Tunnel yang sudah dimiliki pengguna. Setiap VM menjalankan agent kecil yang **menghubungi MyVM lebih dulu**, sehingga VM lain tidak perlu domain, tunnel, atau port masuk. Satu VM adalah alur utama: agent ikut dalam Compose yang sama dan terdaftar otomatis. VM berikutnya ditambahkan dari halaman MyVM.

Pembeda dari Beszel dan Dozzle adalah **kotak hitam container**. Agent mengikuti log sejak container berjalan, lalu mengirim baris terakhir, exit code, dan status OOM saat container mati. Data itu tersimpan di PostgreSQL, sehingga tetap ada setelah `docker rm` atau deploy ulang.

Prometheus dan Grafana **tidak dibutuhkan**. Status, notifikasi, dan grafik riwayat berasal dari data agent yang disimpan di PostgreSQL. Pengguna yang sudah memiliki keduanya bisa mengambil metrik dari endpoint `/metrics`.

```
Browser / HP ─> myvm.example.com ───────┐
                                        ├─ Cloudflare Tunnel ─> VM-1
VM-2: agent ──> myvm-agent.example.com ─┘

VM-1
  network bersama : cloudflared, myvm-frontend, myvm-backend
  network internal: myvm-backend, postgres, agent VM-1
  network proxy   : agent VM-1, proxy Docker
```

Hostname `myvm-agent` hanya diperlukan jika ada VM kedua.

## Model Akses

Login hanya memberi hak memantau. Akses lebih dibuka per VM dan terkunci lagi setelah 30 menit.

| Mode | Syarat | Yang bisa dilakukan |
|---|---|---|
| Pantau | Password + kode authenticator | Melihat resource, container, image, network, log |
| Kontrol | + kode authenticator milik VM itu | Start, stop, restart container |
| Terminal | + kode VM dan private key SSH | Menjalankan perintah di VM sesuai hak akun Linux |

- **Batas tertinggi ditentukan di VM** saat agent dipasang, dengan Pantau sebagai default. MyVM tidak bisa menaikkannya dari jauh.
- **Kode VM diperiksa oleh agent**, bukan oleh MyVM. QR tampil satu kali di halaman MyVM saat VM pertama kali didaftarkan dan tidak disimpan di sana. QR baru hanya bisa dibuat lewat perintah di VM, termasuk untuk VM tempat MyVM berjalan.
- **Private key hanya dibaca di memori browser.** MyVM dan agent hanya meneruskan koneksi SSH yang terenkripsi.
- **Docker diakses lewat proxy** dengan daftar endpoint yang diizinkan. Membuat container, menghapus container, dan `exec` selalu diblokir.
- **Container penting dilindungi.** Agent menolak stop untuk `cloudflared`, semua container MyVM, dan database (PostgreSQL, MySQL, MariaDB, MongoDB, Redis). Restart tetap boleh dengan konfirmasi ulang, kecuali untuk agent dan proxy Docker.
- **Database dikenali dari nama image dan penanda image resminya.** Image kustom yang dibuat dari image resmi ikut terlindungi. Container lain dilindungi dengan label yang hanya bisa diubah di VM.
- **Setiap agent punya kredensial sendiri** yang bisa dicabut dan hanya berlaku untuk data VM itu.
- **Ban bertingkat per IP:** 5 kali gagal diblokir 15 menit, lalu 24 jam, lalu permanen sampai dibuka lewat perintah di VM-1. IP dibaca dari header Cloudflare. Perangkat tepercaya dikenali lewat cookie.
- **Reset password dan username hanya lewat perintah di VM-1.** Semua sesi lama langsung dikeluarkan.
- **Audit log** mencatat login, pembukaan akses, dan tindakan. Isi terminal tidak direkam.

**Risiko yang diterima:** jika VM-1 dikuasai penyerang, halaman MyVM bisa diubah untuk mencuri kode atau kunci saat pengguna memasukkannya, dan VM yang sedang terbuka bisa dikendalikan sampai aksesnya terkunci. Batas mode dan perlindungan container di VM tetap berlaku.

## Key Assumptions to Validate

Harus benar, diuji sebelum backend dibangun:

- [ ] Koneksi agent stabil lewat Cloudflare Tunnel. Uji: prototipe berjalan 24 jam, termasuk saat koneksi diputus paksa. Hasil sementara: empat pemutusan paksa tanpa data yang hilang. Uji 24 jam dilewati.
- [x] Kotak hitam menangkap log sebelum container hilang. Uji: deploy ulang, `docker run --rm`, dan container yang terkena OOM.
- [x] Proxy benar-benar membatasi Docker. Uji: percobaan membuat container, `exec`, dan menghapus harus ditolak, begitu juga stop pada container yang dilindungi.

Penting, bisa disesuaikan jika salah:

- [ ] SSH bisa berjalan di dalam browser, termasuk di HP. Uji: prototipe kecil ke satu VM.
- [x] Agent di dalam container bisa menjangkau SSH milik host. Uji: pada VM dengan firewall aktif.
- [x] PostgreSQL cukup untuk grafik riwayat di VPS dengan RAM 1 GB. Uji: data simulasi 10 VM dengan 30 container selama 30 hari. Hasil: 289 MB di disk, hub 40 MB dan PostgreSQL 230 MB RAM, grafik dijawab dalam 18 ms atau kurang.
- [ ] Orang lain memilih MyVM dibanding Beszel atau Dozzle. Uji: minta 3 sampai 5 pemilik VPS mencobanya.

## MVP Scope

Desain frontend mencakup ketiga mode sekaligus. Backend dibangun bertahap.

**Tahap 0, frontend:** desain dengan Impeccable dan data tiruan yang mengikuti kontrak API. Harus mencakup kondisi belum ada VM, satu VM, banyak VM, agent offline, data basi, log kosong, dan akses terkunci. Tahap berikutnya dimulai setelah desain disetujui.

**Tahap 1, Pantau (MVP):**
- CPU, RAM, dan storage per VM, beserta grafik riwayat
- Status container, jumlah container dan image, serta Docker network
- Log container yang berjalan dan yang berhenti, ditambah kotak hitam
- Notifikasi Telegram dan webhook; VM dinyatakan offline setelah sekitar 90 detik
- Heartbeat ke layanan luar, supaya matinya VM-1 tetap diketahui
- Login, authenticator, ban, dan audit log
- Sensor pola rahasia di log, masa simpan terbatas (log 7 hari secara bawaan, bisa dipilih 3 sampai 30 hari), dan pengecualian per container
- Tampilan HP dan komputer, bisa dipasang sebagai PWA

**Tahap 2, Kontrol:** start, stop, dan restart container.

**Tahap 3, Terminal:** SSH dari browser.

**Teknis:** Vue dan Node.js untuk frontend, Go dan Gin untuk backend, PostgreSQL untuk database, semuanya versi stabil terbaru yang dikunci. Repository berisi folder `frontend/` dan `backend/`, dengan kode agent di dalam `backend/`. GitHub Actions membangun tiga image (frontend, backend, agent) untuk amd64 dan arm64.

**Lisensi:** AGPL-3.0 (diputuskan 26 Desember 2026). Lisensi komersial dan CLA untuk kontributor disiapkan sebelum menerima kontribusi pertama. Jumlah VM dan fitur keamanan tidak dikunci di versi berbayar.

## Not Doing (and Why)

- **SaaS atau multi-tenant:** satu instalasi yang bobol tidak boleh berdampak ke pengguna lain.
- **Peran selain admin:** untuk sementara MyVM hanya memiliki satu role, yaitu admin.
- **Menghentikan atau menghapus container penting:** `cloudflared`, container MyVM, dan database tidak bisa dihentikan atau dihapus dari MyVM.
- **Prometheus dan Grafana sebagai syarat:** memberatkan VPS kecil. Integrasi tetap tersedia lewat `/metrics`.
- **Penyimpanan semua log:** butuh layanan seperti Loki. Kotak hitam cukup untuk mencari penyebab container mati.
- **Menghapus container apa pun:** data di dalam container bisa hilang permanen. Tetap bisa dilakukan dari terminal VM.
- **Membuat container dan deploy Compose:** izinnya praktis setara root.
- **Terminal langsung ke container:** menambah jalur berisiko. `docker exec` tetap bisa dijalankan dari terminal VM.
- **Lupa password lewat web atau email:** menambah jalur serangan.
- **Ban berdasarkan MAC address:** tidak terlihat lewat internet.
- **Passkey:** lebih aman, tetapi lebih rumit. Bisa menyusul sebagai opsi.
- **Kubernetes, Swarm, dan Podman:** di luar kebutuhan pengguna awal.
- **Aplikasi Android dan iOS:** PWA sudah mencukupi.

## Open Questions

- Apakah nama "MyVM" masih tersedia untuk repository dan image, dan cukup mudah dicari?
