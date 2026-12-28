# Product

<!-- impeccable:product-schema 1 -->

## Platform

web

## Stack

Vue 3 dengan Vite di atas Node.js 26 (dipilih pengguna). TypeScript, vue-router, dan pinia: didelegasikan, dipilih karena menjadi pasangan standar Vue. Backend Go + Gin dan PostgreSQL menyusul setelah desain frontend disetujui. Frontend sekarang memakai data tiruan yang mengikuti bentuk API.

## Users

Pemilik satu atau beberapa VPS/VM ber-IP privat yang menjalankan Docker dan memasang MyVM di servernya sendiri. Sebagian adalah pemula, jadi istilah server harus bisa dipahami tanpa menjadi ahli.

Tiga situasi pemakaian sama seringnya:
- Notifikasi masuk di HP, sedang di luar atau malam hari, perlu cepat tahu apa yang rusak dan penyebabnya.
- Pengecekan rutin di komputer beberapa kali sehari.
- Sesi perbaikan yang lama di komputer: membaca log, me-restart container, memakai terminal.

## Product Purpose

Memantau dan mengakses semua VM dengan aman dari satu halaman, lewat HP maupun komputer, tanpa mengekspos IP VM. Berhasil jika sebuah container mati, lalu penyebab dan log terakhirnya terlihat dari HP tanpa SSH, bahkan setelah container itu dihapus.

## Positioning

- **Kotak hitam container:** log terakhir, exit code, dan status OOM tetap tersimpan setelah container dihapus atau di-deploy ulang.
- **Akses dibuka per VM selama 30 menit** dan diperiksa oleh VM itu sendiri, bukan oleh MyVM.

## Operating Context

MyVM berjalan di VM-1 di balik Cloudflare Tunnel. Setiap VM menjalankan agent yang menghubungi MyVM. Pengguna memegang aplikasi authenticator dan private key SSH. Kebanyakan pengguna baru hanya memiliki satu VM.

## Capabilities and Constraints

- Mode per VM: **Pantau** (setelah login), **Kontrol** (+ kode authenticator VM), **Terminal** (+ private key SSH). Terkunci lagi setelah 30 menit. Batas tertinggi ditentukan saat agent dipasang.
- Data: CPU, RAM, storage, status container, jumlah container dan image, Docker network, log, riwayat, notifikasi Telegram dan webhook, audit log.
- Kontrol hanya start, stop, restart. Tidak ada tombol hapus atau buat container.
- `cloudflared`, container MyVM, dan database tidak bisa dihentikan.
- Satu role: admin. Reset password hanya lewat perintah di VM-1.
- Kondisi yang wajib ada: belum ada VM, satu VM, banyak VM, agent offline, data basi, log kosong, akses terkunci.
- Tidak memerlukan Prometheus atau Grafana.
- Bahasa antarmuka: Inggris (default) dan Indonesia.
- Lisensi AGPL-3.0.
- Belum diputuskan: masa simpan data dan batas default peringatan.

## Brand Commitments

Nama: MyVM. Belum ada logo atau aset lain.

## Evidence on Hand

Belum ada data nyata, pengguna, testimoni, atau angka performa. Data di antarmuka adalah contoh dan harus diberi label sebagai data contoh.

## Product Principles

1. Jawab "apa yang rusak dan kenapa" sebelum menampilkan hal lain.
2. Lengkap tetapi bertingkat: ringkasan dulu, detail satu langkah di bawahnya. Tidak ramai, tidak pula menyembunyikan hal penting.
3. Jujur tentang kondisi data: basi, terputus, dan tidak diketahui tidak boleh terlihat sehat.
4. Istilah teknis selalu disertai arti atau tindakan yang bisa dilakukan pemula.
5. Tindakan berisiko terlihat jelas status kuncinya, dan alasan penolakan selalu dijelaskan.

Hasil dianggap gagal jika terlalu ramai, terlalu sederhana, terlihat seperti template dashboard, atau sulit bagi pemula.

## Accessibility & Inclusion

Belum ada standar yang diminta pengguna. Target kerja: WCAG 2.2 AA, status tidak hanya dibedakan lewat warna.
