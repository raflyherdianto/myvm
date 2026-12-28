# Rencana Backend MyVM

Sumber: `docs/ideas/myvm.md` (arah), `frontend/src/api/types.ts` (kontrak data), `DESIGN.md` (tampilan).
Daftar tugas lengkap: `tasks/todo.md`. Status: disetujui 26 Desember 2026. Tahap 0 selesai.

## Ringkasan

Tiga program ditulis dengan Go dalam satu folder `backend/`: **hub** (server MyVM di VM-1), **agent** (satu di tiap VM), dan **proxy Docker** (penjaga pintu ke Docker, memakai image yang sama dengan agent). Frontend yang sudah disetujui tetap dipakai, dan data contohnya diganti data asli sedikit demi sedikit. Urutannya: uji dulu asumsi yang bisa menggagalkan proyek, lalu Pantau, Kontrol, Terminal, dan terakhir rilis.

## Keputusan rancangan

### Susunan

```
Browser ─> cloudflared ─> myvm-frontend (nginx) ─/api─> hub :8080 ─> PostgreSQL
Agent VM lain ─> cloudflared ─────────────────────────> hub :8081 (khusus agent)

Di tiap VM:  hub <── agent ──> proxy Docker ──> /var/run/docker.sock
```

- **Dua port di hub.** Hostname agent hanya bisa mencapai port agent, jadi halaman login tidak ikut terbuka di sana.
- **Folder:** `backend/cmd/myvm`, `backend/cmd/agent`, dan `backend/internal/...`. Hub dan agent berbagi satu definisi pesan supaya tidak pernah berbeda versi diam-diam.
- **Versi:** Go 1.27, Gin, PostgreSQL 19, pgx, goose (migrasi), coder/websocket. Semuanya dikunci. Rilis pustaka yang umurnya kurang dari 7 hari ditunda dulu, karena paket yang disusupi biasanya ketahuan dalam beberapa hari pertama.

### Koneksi agent

- Agent membuka satu WebSocket ke hub, mengirim ping tiap 25 detik, dan menyambung ulang dengan jeda bertambah. Cloudflare memutus koneksi yang diam dan bisa memutus kapan saja saat memperbarui servernya ([dokumentasi](https://developers.cloudflare.com/network/websockets/)), jadi putus koneksi dianggap kejadian biasa.
- Selama terputus, agent menyimpan data di disk lalu mengirimnya setelah tersambung. Setiap catatan punya nomor unik supaya tidak tersimpan dua kali.
- Token pendaftaran berlaku sekali selama 10 menit, lalu ditukar dengan kredensial milik agent itu. Hub hanya menyimpan hash-nya.

### Proxy Docker ditulis sendiri

Proxy yang sudah ada hanya menyaring berdasarkan alamat, tidak tahu container mana yang dilindungi. Proxy MyVM (kecil, tanpa akses jaringan keluar):

- hanya meneruskan daftar pendek: baca container, log, statistik, kejadian, network, image, serta start/stop/restart
- menolak stop untuk container yang dilindungi, **walaupun agent-nya dikuasai penyerang**
- membaca batas mode (Pantau/Kontrol/Terminal) dari setelan di VM itu sendiri
- hanya meneruskan isi jawaban Docker yang dikenal, sehingga environment, perintah, mount, dan label lain tidak pernah keluar
- mengenali database dari nama image **dan** dari penanda yang diwarisi dari image resminya, jadi image kustom seperti `toko-db` yang dibuat dari `postgres` juga terlindungi

### Kode VM dan pembukaan akses

- Rahasia authenticator dibuat dan disimpan agent. Hub hanya meneruskan QR satu kali, dan tidak menyimpannya.
- QR hanya tampil di halaman saat VM itu **pertama kali** mendaftar, paling lama 10 menit, dan hanya untuk halaman yang membuat token pendaftarannya. Kode baru aktif setelah satu kode dari aplikasi dikonfirmasi. Setelah itu, dan untuk VM tempat MyVM berjalan, QR hanya bisa dibuat di VM: `docker exec -it myvm-agent agent new-qr`. Tanpa aturan ini, hub yang dikuasai bisa mengeluarkan agent lalu memintanya mendaftar lagi untuk mendapat QR baru.
- Kalau kodenya benar, **agent** memberi tanda izin acak yang berlaku 30 menit. Browser menyimpannya di cookie yang tidak bisa dibaca skrip dan menyertakannya di setiap tindakan, lalu agent memeriksanya. Hub yang di-restart tidak memperpanjang atau membuka izin apa pun. Agent yang di-restart menutup semua izin.
- Setiap kode hanya bisa dipakai sekali. Lima kali salah berarti blokir 15 menit. Blokir berikutnya dua kali lebih lama, sampai 24 jam, dan kembali ke awal setelah satu kode benar. Hitungannya disimpan di VM, jadi tidak hilang saat agent di-restart. Tanpa kelipatan ini, orang yang berhasil login bisa mencoba 480 kode sehari dan punya peluang sekitar 40% menebak dalam setahun.
- Batas mode diperiksa tiga kali: oleh agent saat membuka akses, oleh agent saat bertindak, dan oleh proxy Docker.
- Tindakan dicatat **sebelum** dikirim, lalu hasilnya ditambahkan di baris baru. Me-restart MyVM sendiri tetap tercatat, dengan keterangan "Hasil tidak diketahui".

### Terminal

- SSH berjalan di dalam browser memakai pustaka SSH resmi Go yang dikompilasi ke WebAssembly. Ukuran program percobaannya 6,8 MB, menjadi 1,9 MB dengan gzip atau 1,4 MB dengan brotli. Versi jadinya bisa sedikit lebih besar, dan hanya diunduh saat Terminal dibuka.
- Agent hanya boleh menyambung ke satu alamat SSH yang ditetapkan di VM.
- Browser mengingat sidik jari server SSH dan memperingatkan kalau berubah, supaya hub yang dikuasai tidak bisa menyamar sebagai VM.

### Login

- Admin pertama dibuat lewat perintah di VM-1, yang menampilkan QR authenticator di terminal. Tidak ada halaman "buat akun pertama", jadi orang asing tidak bisa mendahuluimu.
- Password memakai Argon2id. Cookie sesi `HttpOnly`, `Secure`, `SameSite=Strict`, dan hanya hash-nya yang disimpan. Semua permintaan yang mengubah sesuatu diperiksa asalnya.
- IP dibaca dari `CF-Connecting-IP`, hanya jika permintaan datang dari proxy yang dipercaya.

### Data

- Angka langsung dikirim tiap 10 detik ke browser. Yang disimpan: rata-rata per menit selama 7 hari, lalu per jam selama 90 hari.
- Log kotak hitam: 200 baris terakhir per kejadian (paling banyak 64 KB), disimpan 7 hari. Rahasia disamarkan di agent, sebelum keluar dari VM.

## Hasil Tahap 0 (26 Desember 2026)

Diuji dengan Docker 29.10.2 di VM tiruan. Proxy dan agent berjalan sebagai container tanpa jaringan, tanpa capability, dan hanya baca. Agent berjalan tanpa root.

| Asumsi | Hasil |
|---|---|
| Kotak hitam menangkap log sebelum container hilang | Terbukti: 200 dari 200 container `--rm` berumur pendek, dengan 1 CPU dan sampai 20 container sekaligus |
| Alasan mati bisa dibedakan | Terbukti untuk 11 kasus, termasuk OOM, OOM pada proses anak, restart berulang, `docker stop`, `docker rm -f`, dan deploy ulang |
| Proxy membatasi Docker | Terbukti: 11 permintaan berbahaya ditolak. Membuat container `privileged` dan menghapus container berhasil jika proxy dilewati, jadi ujinya memang menguji sesuatu |
| Ringan untuk VPS kecil | 10 MB (agent) dan 8 MB (proxy) saat mengikuti 30 container yang masing-masing menulis 10 baris per detik |

Batas yang diketahui:

- Log container `--rm` yang mati saat agent sendiri sedang mati tidak bisa diselamatkan. Container biasa tetap tercatat setelah agent menyala lagi.
- Untuk kejadian yang terlewat itu, kode keluar 137, 143, dan 130 dianggap "dihentikan di luar MyVM", kecuali Docker menandainya kehabisan memori.
- Belum diuji pada Docker versi lama dan pada mesin arm64. Untuk arm64 baru terbukti bisa di-build.

## Hasil sampai titik periksa B (26 Desember 2026)

Diuji dengan hub, PostgreSQL 19, proxy Docker, dan agent asli di dua VM tiruan, dibuka lewat Chrome.

| Yang diuji | Hasil |
|---|---|
| `myvm setup`, login, kode authenticator | Berhasil. Kode dan password salah menampilkan sisa percobaan |
| Tambah VM kedua dari halaman | Halaman pindah sendiri 3,6 detik setelah agent dijalankan |
| CPU, RAM, storage, image, network, container | Sama dengan `free`, `df`, dan `docker` |
| Container dihentikan di VM | Terlihat di halaman yang sedang terbuka dalam 2,4 detik, termasuk waktu `docker stop` |
| Container `--rm` yang mati | Alasan dan log terakhir tetap tersimpan |
| Hub mati lalu menyala | Halaman memberi tahu, lalu pulih sendiri dalam 5,4 detik |
| 5 login gagal | Jaringan diblokir, perangkat tepercaya tetap bisa dipakai, `unban` membukanya |
| Ganti password, username | Semua sesi berakhir |
| Pemakaian RAM saat diam | Hub 24 sampai 39 MB, database 60 sampai 71 MB, agent dan proxy masing-masing 6 sampai 15 MB |
| Aksesibilitas (axe, terang dan gelap, komputer dan HP) | 0 pelanggaran di versi asli dan versi contoh |

Catatan:

- CPU container dihitung terhadap seluruh VM, jadi jumlahnya cocok dengan CPU VM. `docker stats` menghitungnya per core.
- Halaman masih memperlakukan semua VM sebagai Pantau. Mode Kendali dan Terminal dibuka di Tahap 2.
- Tanpa HTTP/2, browser hanya membuka 6 koneksi ke satu alamat, jadi banyak tab sekaligus bisa menunggu. Lewat Cloudflare Tunnel browser memakai HTTP/2 atau lebih baru.
- Pemeriksaan balapan data (race detector) dijalankan di titik periksa C, tidak ada temuan.

## Hasil sampai titik periksa C (26 Desember 2026)

Tahap 1 selesai. Diuji dengan hub, PostgreSQL 19, proxy Docker, dan agent asli di dua VM tiruan. Telegram, webhook, dan heartbeat diganti penerima tiruan di dalam lab lewat HTTPS. Pesan ke Telegram yang asli belum dicoba.

| Yang diuji | Hasil |
|---|---|
| Container mati | Pesan terkirim ke Telegram dan webhook. Tautannya membuka penyebab dan log di ukuran HP, juga setelah container dihapus |
| Container yang terus restart | Satu pesan, bukan satu per restart |
| VM terputus lalu kembali | Satu pesan saat terputus, satu saat kembali. Peringatannya tertutup sendiri |
| Container dihentikan dengan sengaja | Tidak ada pesan |
| Rahasia | Token Telegram, alamat webhook, dan alamat heartbeat tidak pernah dikirim balik ke browser. Password di log sudah disamarkan |
| Balapan data (race detector) | Tidak ada, di semua uji termasuk yang memakai database |
| Webhook ke alamat internal | Ditolak saat disimpan dan sekali lagi saat dihubungi |
| Aksesibilitas (axe, terang dan gelap, komputer dan HP) | 0 pelanggaran, tidak ada halaman yang terlalu lebar |

Uji beban (`lab/lab.sh load`): 10 VM, masing-masing 30 container, dengan riwayat 30 hari dan 5 halaman terbuka.

| Yang diukur | Hasil |
|---|---|
| Ukuran database | 289 MB. Hampir semuanya log dari 15.000 kejadian, 200 baris per kejadian. Dengan masa simpan bawaan 7 hari lebih kecil |
| RAM hub | 40 MB dari batas 128 MB |
| RAM PostgreSQL | 230 MB dari batas 256 MB, termasuk cache |
| Waktu tanggap | Nilai tengah 1 sampai 8 ms, paling lambat 18 ms |
| Kiriman ke satu halaman yang terbuka | 33 KB per menit |

Yang ditemukan dan diperbaiki:

- **PostgreSQL kehabisan memori.** Setiap jam dan setiap menyala, hub membaca log semua kejadian untuk mencari yang terakhir. Dengan 15.000 kejadian, PostgreSQL menyentuh batas 256 MB dan memulai ulang. Sekarang hanya log yang dipakai yang dibaca, dan ada uji untuk itu.
- **Mode gelap baru aktif setelah halaman Setelan dibuka.** Artinya pemeriksaan aksesibilitas mode gelap di titik periksa B sebenarnya memeriksa mode terang di sebagian besar halaman. Sudah diulang dengan mode gelap yang benar.
- **Ringkasan menyebut semua aman** padahal batas storage, RAM, atau CPU terlewati. Sekarang ikut tampil dan ikut dihitung.

Setelan baru:

- Batas bawaan peringatan: storage 85%, RAM 90%, CPU 90%. Bisa diubah di halaman Setelan.
- `MYVM_METRICS_TOKEN` (paling sedikit 32 karakter) menyalakan `/metrics`. Tanpa token, alamat itu tidak ada.

Belum diuji: pesan ke Telegram yang asli, Docker versi lama, mesin arm64 asli, dan Cloudflare Tunnel (tugas 22).

## Hasil sampai titik periksa D (26 Desember 2026)

Tinjauan keamanan mencakup login, agent, proxy Docker, dan izin. Yang ditemukan dan diperbaiki, masing-masing dengan uji:

| Temuan | Perbaikan |
|---|---|
| Orang yang sudah tahu password bisa menebak kode login dari banyak jaringan sekaligus, karena hitungannya per IP | Semua browser yang belum dikenal berbagi 30 kode salah per hari. Perangkat tepercaya tidak terpengaruh |
| Hub yang dikuasai bisa mengirim nama VM berisi perintah terminal, yang aktif saat pemilik menjalankan `new-qr` | Agent menolak nama yang tidak sesuai aturan |
| Tindakan yang memutus koneksi, misalnya restart MyVM sendiri, tidak masuk audit | Dicatat sebelum dikirim. Kalau tidak bisa dicatat, tindakan tidak dijalankan |
| Mengunci akses bisa diabaikan agent saat 10 tindakan sedang berjalan | Semua yang menyangkut akses tidak lagi ikut antrean |
| Catatan kode yang rusak di VM tidak bisa dipulihkan dengan `new-qr` | `new-qr` membuat catatan baru |
| Kode VM bisa dipasang ulang dari halaman kalau berkasnya rusak | Berkas yang tidak terbaca dianggap ada, jadi hanya `new-qr` di VM yang bisa menggantinya |
| Go 1.27.4 punya empat celah yang sudah dikenal (`govulncheck`) | Memakai Go 1.27.5. Pustaka Go dan npm bersih |

Uji browser dengan hub asli juga menemukan dua kesalahan biasa, keduanya sudah diperbaiki:

- **Langkah QR kadang terlewat** saat menambah VM. VM baru sudah dianggap terhubung sebelum agent-nya menyebutkan batas modenya, jadi halaman mengira VM itu hanya boleh dipantau. Sekarang VM baru dianggap terhubung setelah agent melapor.
- **Jendela "Buka akses" tidak berubah** setelah `new-qr` dijalankan, sampai ditutup dan dibuka lagi.

Hasil uji: 25 uji halaman dengan data contoh, 15 uji halaman dengan hub asli, semua uji Go, uji database, uji proxy dan kotak hitam di lab, serta pemeriksaan balapan data lulus. Program untuk amd64 dan arm64 berhasil dibuat, tetapi yang arm64 belum pernah dijalankan.

Yang tetap menjadi batas, dan diterima di dokumen arah:

- Hub yang dikuasai penyerang bisa bertindak di sebuah VM **selama admin membuka aksesnya**, karena kode dan izin lewat di sana. Ia tetap tidak bisa menghentikan container yang dilindungi, melewati batas mode, membuat atau menghapus container, atau memakai kode dua kali.
- Hub yang sudah dikuasai saat VM didaftarkan bisa menyalin QR yang lewat. Kalau ragu, jalankan `agent new-qr` di VM: QR-nya tidak melewati hub sama sekali.
- Orang yang berhasil login bisa membuat kode sebuah VM terblokir dengan sengaja salah lima kali. `agent new-qr` di VM membukanya.

## Perubahan arah (28 Desember 2026): rilis dulu, Terminal belakangan

MyVM harus segera bisa dipakai di VPS sungguhan. Tahap 4 (rilis) dikerjakan sebelum Tahap 3 (Terminal), dan pemasangannya disederhanakan:

- `myvm init` membuat `compose.yml` dan `.env` dengan rahasia acak. `.env` yang sudah ada tidak pernah diganti.
- Satu hostname untuk halaman dan agent. nginx meneruskan `/agent/` ke port agent. `MYVM_AGENT_URL` hanya perlu diisi kalau ingin hostname terpisah, misalnya karena halaman dilindungi Cloudflare Access.
- Satu workflow: uji, lalu kirim image. Push ke `main` menjadi `latest`, tag `v1.0.0` menjadi versi `1.0.0`. Pemindaian image dan tanda tangan terpisah tidak dipakai. Gantinya `govulncheck`, `npm audit`, SBOM, dan provenance.
- Hanya tunnel yang boleh ada di jaringan `myvm-web`, karena MyVM percaya alamat pengunjung yang disebut dari sana.

`lab/install.sh` memasang image yang sebenarnya di VM tiruan kosong, dan `npm run e2e:install` mengujinya dari login sampai pembaruan.

## Hasil Tahap 3: Terminal

- Browser membuka WebSocket ke hub. Hub meminta agent, dan agent membawa sambungan kedua ke hub yang tersambung ke `sshd`. Yang lewat hanya data yang sudah dienkripsi SSH.
- Agent menemukan VM-nya sendiri lewat alamat pertama jaringan Docker-nya (`MYVM_SSH=host:22`). Ini juga berlaku di jaringan internal, jadi agent di VM hub tidak perlu akses internet.
- Izin diperiksa agent setiap detik. Terminal ditutup di VM saat akses dikunci atau waktunya habis, walaupun hub tidak meminta.
- Private key dipilih di halaman terminal, bukan di jendela kode. Urutannya jadi: kode dulu, lalu kunci. Salah pilih kunci tidak menghabiskan kode.
- SSH berjalan di worker sendiri. Menutup terminal mematikan worker itu, sehingga kuncinya ikut hilang.
- Kebijakan keamanan halaman bertambah `wasm-unsafe-eval` saja. xterm.js ditangani di `src/ssh/screen.ts` supaya `style-src 'self'` tetap berlaku. Tes halaman contoh sekarang berjalan di bawah kebijakan yang sama.

`npm run e2e:install` menguji semuanya dengan `sshd` asli, firewall yang hanya membuka port 22, dan rekaman lalu lintas yang diperiksa dari private key, passphrase, dan teks yang diketik.

## Hasil uji di VM asli

28 Desember 2026, satu VM hub dan satu VM lain yang agent-nya lewat Cloudflare Tunnel, versi `c05a2a3`. Koneksi diputus dengan me-restart atau mematikan container halaman.

| Gangguan | Tersambung lagi |
|---|---|
| Restart, tiga kali | 1 sampai 2,3 detik |
| Mati 2,5 menit | 26 detik setelah halaman menyala |

Dari pukul 15.18 sampai 15.36 UTC tidak ada menit yang hilang di kedua VM, dan tidak ada putus lain di luar keempat gangguan itu. Uji 24 jam dilewati atas keputusan pemilik proyek, jadi kestabilan jangka panjang belum terbukti.

Pembaruan ke `4d5c2a2` pada hari yang sama menghilangkan satu menit riwayat di VM hub, karena agent baru menyimpan rata-rata saat menit berikutnya dimulai. Sejak 1.1.0 agent menyimpannya juga saat berhenti.

## Tambahan pada desain yang disetujui

Saat mencocokkan desain dengan cara kerja Docker, ada empat keadaan yang belum tertampung. Semuanya memakai tampilan yang sudah ada, hanya kalimatnya yang baru:

1. **Container yang selesai sendiri** (kode 0, misalnya tugas migrasi): bukan masalah, tampil netral dengan kalimat "Selesai dengan normal".
2. **Container yang dihentikan di luar MyVM** (`docker stop`, `docker compose down`): tampil netral dengan kalimat "Dihentikan di luar MyVM".
3. **Container yang mati lalu hidup lagi sendiri** karena `restart: unless-stopped`. Ini kasus paling umum. Kejadiannya tetap masuk "Riwayat mati" dan tetap dikirim sebagai notifikasi, paling banyak satu per 10 menit untuk tiap container.
4. **Catatan VM** seperti "Toko online": diisi lewat setelan agent di VM.
5. **VM tanpa kode**: jendela "Buka akses" menampilkan perintah `new-qr`, lalu berubah sendiri setelah kodenya dibuat.
6. **Tindakan yang sedang berjalan** dan alasan saat gagal, termasuk pesan dari Docker.

## Tempat pengujian

Lab menjalankan salinan program di disk Linux-nya sendiri. WSL bisa mencampur isi lama dan baru dari berkas di disk Windows yang baru diganti, dan programnya langsung mati dengan kode 139.

Docker di WSL dipakai juga oleh container lain di komputer ini. MyVM diuji di "VM tiruan": dua container Docker-di-dalam-Docker bernama `myvm-lab-vm1` dan `myvm-lab-vm2`, masing-masing dengan Docker sendiri dan batas RAM 1 GB. Agent hanya melihat Docker di dalam VM tiruan, jadi tidak bisa membaca atau menghentikan container di luar itu. Konsekuensinya: kedua container ini berjalan dengan mode `privileged`.

`lab/lab.sh stack` menjalankan MyVM lengkap di VM tiruan pertama, `join <token>` menyambungkan yang kedua, dan `samples` mengisi keduanya dengan container dalam semua keadaan. Halaman yang memakai hub itu: `MYVM_HUB=http://127.0.0.1:18080 npm run dev` di `frontend/`. Versi dengan data contoh: `npm run dev:demo`.

Uji otomatis:

| Perintah | Isi |
|---|---|
| `lab/lab.sh test` dan `lab/lab.sh db` | Kotak hitam, proxy, dan semua yang memakai PostgreSQL |
| `lab/lab.sh race` | Balapan data di semua uji |
| `lab/lab.sh load` | Uji beban, dihapus lagi setelah selesai |
| `npm run e2e` | Halaman dengan data contoh |
| `npm run e2e:hub` | Halaman dengan hub asli. Memakai database sendiri, `lab/lab.sh stack` mengembalikan data lab yang biasa |

### Catatan ruang disk

Diperiksa 26 Desember 2026: `C:` tersisa 16,7 GB dari 235,8 GB, dan `D:` tersisa 65,5 GB. Disk WSL adalah satu file di `C:` berukuran 62 GB. Dari dalam WSL ruang kosongnya tampak 898 GB, jadi Docker tidak akan berhenti sendiri sebelum `C:` penuh. File itu juga tidak otomatis mengecil setelah isinya dihapus.

Pemakaian nyata setelah Tahap 0: 71 MB untuk kedua VM tiruan, dan file disk WSL tidak bertambah. Sisa `C:` turun ke sekitar 13 GB karena `pagefile.sys` milik Windows membesar saat WSL menyala.

Selama Tahap 1 `C:` dua kali turun ke 7-8 GB dan pulih sendiri ke 11-13 GB tanpa menyalakan ulang Windows. Penyebabnya tetap `pagefile.sys`, yang membesar saat beberapa pekerjaan berat berjalan bersamaan. File disk WSL tetap 62 GB. Karena itu pekerjaan berat dijalankan bergantian.

| Kebutuhan (perkiraan awal) | Ruang |
|---|---|
| Dua VM tiruan, termasuk PostgreSQL dan uji beban (tahap 0-3) | 2-3 GB |
| Tambahan saat membangun tiga image (tahap 4) | sekitar 3 GB |

Aturan lab:

- `lab.sh` menolak menyala jika sisa `C:` di bawah 10 GB, dan mencatat sisa ruang sebelum dan sesudah setiap uji.
- Uji beban berhenti sendiri jika data kedua VM tiruan melewati 5 GB.
- Log container di lab dibatasi 10 MB per container.
- Cache build Go ditaruh di `D:`.
- Perintah hapus lab juga menghapus volume milik lab, dan hanya milik lab.

## Tahapan

| Tahap | Tugas | Hasil yang bisa dicoba |
|---|---|---|
| 0. Uji asumsi | 1-3 | Bukti bahwa kotak hitam dan proxy Docker bekerja |
| 1. Pantau | 4-13 | Halaman MyVM dengan data asli, login, notifikasi |
| 2. Kontrol | 14-15 | Start, stop, restart dengan kode VM |
| 3. Terminal | 16-17 | SSH dari browser |
| 4. Rilis | 18-22 | Tiga image, GitHub Actions, panduan pasang |

Di akhir setiap tahap ada titik periksa: semua uji lolos, alurnya dicoba di browser, dan hasilnya dilaporkan sebelum lanjut.

## Risiko

| Risiko | Dampak | Penanganan |
|---|---|---|
| Log hilang karena container dihapus sangat cepat | Tinggi, ini pembeda utama MyVM | Diuji paling awal (tugas 3) dengan `--rm`, deploy ulang, dan OOM |
| Proxy Docker punya celah | Tinggi, setara root di VM | Menolak secara bawaan, uji untuk setiap alamat terlarang, tinjauan keamanan sebelum tahap 2 selesai |
| Koneksi agent putus lewat Cloudflare | Sedang | Sambung ulang, simpan di disk, diuji dengan pemutusan paksa (tugas 22). Uji 24 jam dilewati |
| Agent tidak bisa menjangkau SSH host karena firewall | Sedang | Diuji di tugas 16. Panduan memuat aturan firewall yang tepat |
| PostgreSQL terlalu berat untuk VPS 1 GB | Sedang | Uji beban 10 VM x 30 container x 30 hari di tugas 10 |
| Hub dikuasai penyerang | Tinggi | Diterima di dokumen arah. Dampaknya dibatasi oleh kode, izin, dan perlindungan di sisi VM |

## Yang dibutuhkan dari pemilik proyek, saat waktunya tiba

- **Tugas 11:** token bot Telegram untuk percobaan. Diisi langsung di halaman, tidak perlu ditulis di chat.
- **Tugas 20:** nama akun atau organisasi GitHub, untuk alamat image.
- **Tugas 22:** VM asli dan Cloudflare Tunnel untuk uji 24 jam.
