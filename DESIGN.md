---
name: MyVM
description: Papan kunci untuk memantau VM dan meminjam akses selama 30 menit
colors:
  rail: "#123c33"
  rail-up: "#1b4d42"
  rail-line: "#2a5d51"
  on-rail: "#e6f1ec"
  on-rail-mute: "#a5c6ba"
  floor: "#edf3ef"
  panel: "#fbfdfc"
  sunk: "#e2ebe6"
  ink: "#10231e"
  mute: "#4c635b"
  line: "#cbd9d2"
  edge: "#73897f"
  act: "#123c33"
  act-up: "#1d5548"
  on-act: "#ffffff"
  link: "#1c5a4b"
  brass: "#f4c430"
  brass-up: "#ffd651"
  on-brass: "#10231e"
  peg: "#b7a06a"
  crit: "#b92a18"
  crit-bg: "#fbe9e5"
  crit-line: "#e5b4aa"
  crit-ink: "#7e1a0d"
  crit-mute: "#6b3a31"
  ok: "#1a7350"
  warn: "#8f4a08"
  warn-bg: "#fbeedc"
  fill: "#2f6e5d"
  fill-high: "#b4501a"
  log: "#1a1310"
  log-ink: "#f1e4df"
  log-mute: "#a98f87"
  log-err: "#ff9c87"
  log-warn: "#f2c06b"
  tag-0: "#2b59d9"
  tag-1: "#a81e72"
  tag-2: "#2c9dbb"
  tag-3: "#6a48c9"
  rail-dark: "#0a2a23"
  rail-up-dark: "#164036"
  rail-line-dark: "#1f4c41"
  floor-dark: "#0d1b16"
  panel-dark: "#14261f"
  sunk-dark: "#1d332b"
  ink-dark: "#e4efea"
  mute-dark: "#a3b9b0"
  line-dark: "#294238"
  edge-dark: "#6f877d"
  act-dark: "#cfe5db"
  act-up-dark: "#e6f4ed"
  on-act-dark: "#0d231c"
  link-dark: "#9fd6c0"
  crit-dark: "#ff8a75"
  crit-bg-dark: "#3a1812"
  crit-line-dark: "#6a3127"
  crit-ink-dark: "#ffc4b8"
  crit-mute-dark: "#e3aca0"
  ok-dark: "#62c79a"
  warn-dark: "#f0b061"
  warn-bg-dark: "#35260f"
  fill-dark: "#58a88d"
  fill-high-dark: "#e28a4c"
  log-dark: "#0c0a09"
  tag-0-dark: "#5b84f5"
  tag-1-dark: "#bf3f8a"
  tag-2-dark: "#43adc9"
  tag-3-dark: "#8a66e0"
typography:
  display:
    fontFamily: "'Atkinson Hyperlegible Next Variable', system-ui, sans-serif"
    fontSize: "2rem"
    fontWeight: 700
    lineHeight: 1.22
    letterSpacing: "-0.015em"
  headline:
    fontFamily: "'Atkinson Hyperlegible Next Variable', system-ui, sans-serif"
    fontSize: "1.75rem"
    fontWeight: 700
    lineHeight: 1.25
    letterSpacing: "-0.01em"
  title:
    fontFamily: "'Atkinson Hyperlegible Next Variable', system-ui, sans-serif"
    fontSize: "1.25rem"
    fontWeight: 700
    lineHeight: 1.25
    letterSpacing: "-0.01em"
  title-small:
    fontFamily: "'Atkinson Hyperlegible Next Variable', system-ui, sans-serif"
    fontSize: "1.0625rem"
    fontWeight: 700
    lineHeight: 1.25
    letterSpacing: "0"
  body:
    fontFamily: "'Atkinson Hyperlegible Next Variable', system-ui, sans-serif"
    fontSize: "1rem"
    fontWeight: 400
    lineHeight: 1.5
    fontFeature: "tabular-nums"
  body-small:
    fontFamily: "'Atkinson Hyperlegible Next Variable', system-ui, sans-serif"
    fontSize: "0.875rem"
    fontWeight: 400
    lineHeight: 1.4286
  label:
    fontFamily: "'Atkinson Hyperlegible Next Variable', system-ui, sans-serif"
    fontSize: "0.9375rem"
    fontWeight: 600
    lineHeight: 1.5
  code-input:
    fontFamily: "'Atkinson Hyperlegible Next Variable', system-ui, sans-serif"
    fontSize: "1.5rem"
    fontWeight: 600
    letterSpacing: "0.28em"
  mono:
    fontFamily: "'Atkinson Hyperlegible Mono Variable', ui-monospace, monospace"
    fontSize: "0.875rem"
    fontWeight: 400
    lineHeight: 1.7
rounded:
  sm: "6px"
  md: "8px"
  lg: "12px"
  xl: "16px"
spacing:
  xs: "4px"
  sm: "8px"
  md: "12px"
  lg: "16px"
  xl: "24px"
  2xl: "32px"
components:
  button-primary:
    backgroundColor: "{colors.act}"
    textColor: "{colors.on-act}"
    rounded: "{rounded.md}"
    padding: "8px 16px"
    height: "40px"
  button-primary-hover:
    backgroundColor: "{colors.act-up}"
  button-line:
    backgroundColor: "transparent"
    textColor: "{colors.ink}"
    rounded: "{rounded.md}"
    padding: "8px 16px"
    height: "40px"
  button-brass:
    backgroundColor: "{colors.brass}"
    textColor: "{colors.on-brass}"
    rounded: "{rounded.md}"
    padding: "8px 16px"
    height: "48px"
  button-brass-hover:
    backgroundColor: "{colors.brass-up}"
  button-danger:
    backgroundColor: "#b92a18"
    textColor: "#ffffff"
    rounded: "{rounded.md}"
    padding: "8px 16px"
    height: "40px"
  button-danger-hover:
    backgroundColor: "#9c2112"
  button-disabled:
    backgroundColor: "{colors.sunk}"
    textColor: "{colors.mute}"
  input:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.ink}"
    rounded: "{rounded.md}"
    padding: "8px 12px"
    height: "40px"
  panel:
    backgroundColor: "{colors.panel}"
    rounded: "{rounded.lg}"
  segmented:
    backgroundColor: "{colors.sunk}"
    textColor: "{colors.mute}"
    rounded: "{rounded.md}"
    padding: "3px"
  segmented-selected:
    backgroundColor: "{colors.panel}"
    textColor: "{colors.ink}"
    rounded: "{rounded.sm}"
  rail-link:
    textColor: "{colors.on-rail}"
    rounded: "{rounded.md}"
    padding: "8px 12px"
    height: "40px"
  rail-link-active:
    backgroundColor: "{colors.rail-up}"
  loan-chip:
    backgroundColor: "{colors.brass}"
    textColor: "{colors.on-brass}"
    rounded: "{rounded.md}"
    padding: "4px 5px 4px 12px"
    height: "40px"
  log-view:
    backgroundColor: "{colors.log}"
    textColor: "{colors.log-ink}"
    typography: "{typography.mono}"
    rounded: "{rounded.md}"
    padding: "16px"
---

# Design System: MyVM

## Overview

**Creative North Star: "Papan Kunci Pos Jaga"**

MyVM terlihat seperti papan kunci di pos jaga. Setiap VM punya gantungan sendiri di rel hijau botol. Akses adalah kunci yang dipinjam selama 30 menit lalu dikembalikan. Saat akses terbuka, gantungan lepas dari kaitnya dan pindah ke kepala halaman bersama hitung mundur. Kaitnya kosong sampai kunci kembali.

Halaman kerjanya terang dan tenang: lantai hijau pucat, panel putih kehijauan, garis tipis. Warna kuat dipakai sedikit dan selalu punya arti. Masalah mendapat ruang paling besar, lengkap dengan penyebab dan log terakhir. Halaman ini bukan dashboard gelap berisi kartu angka yang membuat semua angka tampak sama penting.

Tampilan terang adalah bawaan. Pengguna bisa memilih gelap atau mengikuti perangkat di Pengaturan. Tampilan gelap punya nilai token sendiri, bukan hasil pembalikan warna.

**Key Characteristics:**
- Rel hijau botol di kiri pada layar lebar, navigasi bawah pada layar sempit.
- Kuning kuningan berarti akses sedang terbuka atau sedang dibuka.
- Gantungan dengan warna dan bentuk sendiri menandai tiap VM di semua halaman.
- Status selalu ditulis dengan kata, tidak hanya dengan warna.
- Log berada di bidang gelap dengan huruf mono, juga pada tampilan terang.
- Hampir datar: kedalaman datang dari beda warna bidang dan garis 1px.

## Colors

Hijau botol dan hijau pucat menjadi dasar, kuningan menandai akses, dan empat warna plastik menandai VM. Nilai tanpa akhiran adalah tampilan terang. Akhiran `-dark` di frontmatter adalah nilai token yang sama saat `data-look='dark'`. Token tanpa pasangan `-dark` memakai satu nilai di kedua tampilan.

### Primary
- **Hijau Botol** (`rail`, #123c33): rel navigasi, navigasi bawah, halaman login, dan layar terminal yang terkunci. Baris aktif dan hover memakai `rail-up`, garis pemisah memakai `rail-line`, teks memakai `on-rail` dan `on-rail-mute`.
- **Hijau Tindakan** (`act`, #123c33): tombol utama, pilihan aktif, checkbox, dan radio. Pada tampilan gelap berubah menjadi hijau pucat (#cfe5db) dengan teks gelap.
- **Hijau Tautan** (`link`, #1c5a4b): tautan dan tombol berbentuk teks.

### Secondary
- **Kuningan** (`brass`, #f4c430): chip akses, panel akses terbuka, kait yang ditinggalkan gantungan, tombol untuk membuka akses, dan prompt terminal yang sedang terbuka. Teks di atasnya selalu `on-brass` (#10231e). Nilainya sama di kedua tampilan.
- **Logam Kusam** (`peg`, #b7a06a): kait dari gantungan yang masih tergantung, dan kait kosong saat belum ada VM.

### Tertiary
Empat warna plastik untuk identitas VM. Grafik CPU dan RAM milik VM memakai warna gantungan VM itu.
- **Cobalt** (`tag-0`, #2b59d9)
- **Magenta** (`tag-1`, #a81e72)
- **Sian** (`tag-2`, #2c9dbb)
- **Violet** (`tag-3`, #6a48c9)

### Neutral
- **Lantai** (`floor`, #edf3ef): latar halaman.
- **Panel** (`panel`, #fbfdfc): latar tabel, formulir, dialog, dan bagian isi.
- **Cekung** (`sunk`, #e2ebe6): jalur meter, dasar pilihan bersegmen, panel akses terkunci, tombol nonaktif, dan bagian grafik tanpa data.
- **Tinta** (`ink`, #10231e): teks utama. **Tinta Redup** (`mute`, #4c635b): keterangan, waktu, judul kolom, dan data lama.
- **Garis** (`line`, #cbd9d2): pemisah baris dan sisi bawah panel. **Tepi** (`edge`, #73897f): batas input, tombol garis, dan pilihan.

### Status dan bidang log
- **Merah Masalah** (`crit`, #b92a18): container yang mati karena masalah dan pesan kesalahan. Bidang insiden memakai `crit-bg`, `crit-line`, `crit-ink`, dan `crit-mute`.
- **Hijau Sehat** (`ok`, #1a7350): container yang jalan, VM sehat, dan pesan tersimpan.
- **Kuning Tua Peringatan** (`warn`, #8f4a08): container yang sedang memulai ulang dan angka pemakaian mulai 85%. Catatan penting memakai bidang `warn-bg`.
- **Isi Meter** (`fill`, #2f6e5d): pemakaian biasa. Mulai 85% isinya menjadi `fill-high` (#b4501a).
- **Bidang Log** (`log`, #1a1310): log, perintah, dan terminal. Teks `log-ink`, waktu `log-mute`, peringatan `log-warn`, kesalahan `log-err`.

### Named Rules
**The Kuningan Rule.** Sebagai warna bidang, tombol, kait, atau teks, kuningan berarti akses sedang terbuka atau sedang dibuka. Kait gantungan yang masih tergantung memakai logam kusam, bukan kuningan.

**The Gantungan Rule.** Warna gantungan menjawab "VM yang mana", tidak pernah "bagaimana keadaannya". Bentuknya ikut membedakan, jadi VM tetap dikenali tanpa melihat warna.

**The Status Rule.** Merah, kuning tua, dan hijau status dipakai untuk keadaan dan akibatnya, dan selalu ditemani kata. Warna status tidak dipakai untuk menandai identitas VM.

**The Sengaja Mati Rule.** Container yang dihentikan admin tampil dengan tinta netral dan bidang panel biasa, tidak pernah merah. Alasannya diputuskan di satu tempat: `stoppedOnPurpose` di `src/lib/vm-state.ts`.

**The Data Lama Rule.** Angka lama dari VM yang terputus dibuat redup, meternya abu-abu (`edge`), dan waktunya ditulis. Nilai yang tidak diketahui ditulis "Tidak diketahui", bukan nol. Bagian grafik tanpa data diisi `sunk`.

## Typography

**Display dan Body Font:** Atkinson Hyperlegible Next Variable (cadangan system-ui, sans-serif)
**Label/Mono Font:** label memakai huruf yang sama; log dan perintah memakai Atkinson Hyperlegible Mono Variable (cadangan ui-monospace, monospace)

Satu keluarga huruf yang mudah dibaca untuk semua teks antarmuka. Jenjang dibuat dengan ukuran dan ketebalan. Angka selalu tabular supaya hitung mundur dan kolom tidak bergeser.

### Hierarchy
- **Display** (700, 2rem, 1.22, -0.015em): hanya kalimat penyebab pada panel insiden. Menjadi 1.625rem sampai lebar layar 859px.
- **Headline** (700, 1.75rem, 1.25, -0.01em): satu judul per halaman. Menjadi 1.5rem sampai lebar layar 859px.
- **Title** (700, 1.25rem, 1.25, -0.01em): judul bagian dan angka pemakaian utama.
- **Title Small** (700, 1.0625rem, 1.25): subjudul, panel akses, dan nilai fakta.
- **Body** (400, 1rem, 1.5): teks biasa. Paragraf penjelasan dibatasi 44 sampai 54ch.
- **Body Small** (400, 0.875rem, 1.4286): keterangan di bawah nama, waktu, dan bantuan formulir.
- **Label** (600, 0.9375rem, 1.5): judul kolom dan nama ukuran, dengan huruf biasa.
- **Code Input** (600, 1.5rem, 0.28em): kolom kode enam angka.
- **Mono** (400, 0.875rem, 1.7): log dan perintah. Terminal memakai 0.9375rem dengan line-height 1.6.

### Named Rules
**The Satu Suara Rule.** Kalimat penyebab masalah adalah teks terbesar di halaman. Angka CPU, RAM, dan storage tidak boleh lebih besar darinya.

## Layout

Layar lebar memakai dua kolom: rel 264px yang tetap terlihat, lalu area utama paling lebar 1440px dengan padding 24px 32px 64px. Jarak antarbagian 24px. Panel isi memakai padding 20px sampai 24px, sel tabel 12px 16px.

Sampai lebar layar 859px, rel diganti navigasi bawah berisi empat tujuan. Padding area utama menjadi 16px di sisi, jarak antarbagian menjadi 20px, dan tombol serta input menjadi setinggi 44px. Navigasi bawah, dialog, dan pesan singkat memperhitungkan `safe-area-inset-bottom`.

Jarak yang paling sering dipakai adalah 8, 12, 16, 24, dan 32px. Bagian dalam komponen yang padat juga memakai 4, 6, 10, dan 14px, jadi modul 8px adalah arah umum, bukan kisi yang ketat.

Titik perubahan:
- **Layar 859px:** rel menjadi navigasi bawah, formulir dan grafik menjadi satu kolom, dialog menempel di bawah.
- **Layar 1023px:** penjelasan container mati menjadi satu kolom.
- **Layar 1099px:** panel insiden, ringkasan VM, dan panel terputus menjadi satu kolom.
- **Wadah 859px dan 420px:** tabel VM menjadi daftar tiga kolom, lalu nama dan status mengambil baris penuh.
- **Wadah 719px:** tabel container dan tabel audit menjadi daftar.

Pada halaman ringkasan, insiden selalu berada di atas tabel VM. Jika hanya ada satu VM, ringkasan langsung menampilkan detail VM itu.

### Named Rules
**The Lebar Wadah Rule.** Tabel VM, tabel container, dan tabel audit menjadi daftar berdasarkan lebar wadahnya dengan `@container`, bukan lebar jendela. Peran tabel ditulis dengan `role` supaya artinya tetap ada setelah `display` berubah.

## Elevation & Depth

Hampir datar. Urutan lantai, panel, dan bidang cekung membentuk kedalaman, dibantu garis 1px. Bayangan lembut hanya untuk benda yang benar-benar melayang di atas isi.

### Shadow Vocabulary
- **Garis Panel** (`0 1px 0 var(--line)`): tepi bawah tipis pada panel.
- **Segmen Terpilih** (`0 1px 2px rgb(16 35 30 / 0.18)`): pilihan aktif pada kontrol bersegmen.
- **Chip Menempel** (`0 4px 14px rgb(16 35 30 / 0.2)`): chip akses yang tetap terlihat saat halaman HP digulir.
- **Pesan Singkat** (`0 8px 24px rgb(6 20 16 / 0.3)`): pesan bahwa akses sudah dikunci atau habis.
- **Dialog** (`0 24px 64px rgb(6 20 16 / 0.35)`): dialog buka akses di atas latar `rgb(8 28 23 / 0.55)`.

### Named Rules
**The Melayang Rule.** Bayangan yang menyebar hanya untuk chip menempel, pesan singkat, dan dialog. Panel di dalam alur halaman cukup memakai garis tepi bawah.

## Shapes

Sudut membulat sedang. Kontrol kecil di dalam wadah memakai 6px, tombol dan input 8px, panel 12px, dialog dan kartu login 16px. Dialog di HP hanya membulat di sisi atas. Meter setinggi 8px dengan sudut 4px, dan titik kiri isinya rata.

Bentuk khasnya adalah gantungan plastik dengan lubang, label putih, dan kait. Ada empat siluet: atas bersudut, kapsul, lancip di bawah, dan segi delapan. Untuk empat VM pertama, tiap warna punya bentuk sendiri. Sesudah itu bentuk bergeser satu langkah terhadap warna di setiap kelompok empat, sehingga pasangan warna dan bentuk baru berulang setelah enam belas VM.

Ikon berasal dari Lucide bergaya garis, umumnya 16 sampai 24px, dan mengikuti warna teks. Ikon keadaan selalu berdampingan dengan kata.

## Components

### Buttons
Padat dan tegas, dengan kata kerja yang jelas.
- **Shape:** sudut 8px, tinggi minimum 40px, padding 8px 16px, tebal 600. Tinggi menjadi 44px sampai lebar layar 859px.
- **Primary:** `act` dengan teks `on-act`; hover memakai `act-up`.
- **Line:** transparan dengan garis `edge`; hover memakai campuran `ink` 7%.
- **Brass:** hanya untuk membuka akses. Hover memakai `brass-up`. Tombol kirim di dialog setinggi 48px.
- **Danger:** #b92a18 dengan teks putih, hanya untuk konfirmasi menghentikan container. Hover #9c2112.
- **Active / Disabled:** turun 1px saat ditekan. Nonaktif memakai `sunk` dan teks `mute`.

### Focus
Garis luar 3px dengan jarak 2px. Warnanya diambil dari `--focus` milik bidang di belakangnya: `tag-0` pada lantai dan panel, `brass` pada bidang gelap (rel, log, kotak perintah, terminal terkunci), dan `on-brass` pada bidang kuningan. Garis fokus harus tetap jelas terhadap bidang tepat di belakangnya.

### Inputs / Fields
Label selalu terlihat di atas kolom.
- **Style:** latar `panel`, garis 1px `edge`, sudut 8px, tinggi 40px, dan 44px sampai lebar layar 859px.
- **Error:** garis 2px `crit` ditambah kalimat merah tebal 600 di bawah kolom. Kalimatnya menyebut sisa percobaan jika ada batas.
- **Pilihan mode:** kotak 8px dengan radio dan penjelasan. Yang terpilih memakai garis ganda `act` dan latar `act` 6%.

### Segmented control
Dasar `sunk` dengan bantalan 3px. Pilihan aktif naik ke `panel`. Dipakai untuk rentang waktu, bahasa, tampilan, masa simpan log, dan tab container.

### Panels
Latar `panel`, sudut 12px, garis tepi bawah. Isi yang berbeda dalam satu panel dipisah dengan garis `line`, bukan dengan kartu di dalam kartu.

### Navigation
- **Rel:** tautan setinggi 40px dengan ikon 18px. Aktif memakai `rail-up` dan tebal 700. Jumlah peringatan berada di lencana merah.
- **Papan VM:** setiap baris minimal 64px berisi kait, nama, dan satu kalimat keadaan. Saat akses terbuka, kalimatnya menjadi jam berakhir berwarna kuningan.
- **Navigasi bawah:** ikon 22px di atas kata. Aktif memakai teks putih dan bidang `rail-up`.

### Gantungan (KeyTag)
Komponen khas. Tiga keadaan: tergantung dengan kait logam kusam, lepas dan tampil sendiri di halaman, atau kait kosong. Kait kosong berwarna kuningan jika kuncinya sedang dipinjam dan logam kusam jika memang belum ada VM. SVG disembunyikan dari pembaca layar karena nama VM selalu tertulis di dekatnya.

### Chip akses dan panel akses
Chip kuningan di kepala halaman berisi gantungan, nama VM, sisa waktu tebal, dan tombol kunci. Di bawah dua menit, sisa waktu digarisbawahi dan tombol perpanjang muncul. Di HP chip menempel 8px dari atas. Panel akses di halaman VM memakai `sunk` saat terkunci dan berubah menjadi kuningan penuh saat terbuka.

### Panel insiden
Bidang `crit-bg` di kiri memuat kalimat penyebab, penjelasan, VM, waktu mati, kode keluar, dan tindakan. Bidang `log` di kanan memuat delapan baris terakhir. Di HP log turun ke bawah dan menampilkan empat baris terakhir.

### Tabel dan daftar
Seluruh baris bisa ditekan lewat tautan nama. Hover memakai `sunk` 55%. Baris container yang mati karena masalah memakai `crit-bg` 60%; yang sengaja dihentikan tidak diberi warna.

### Meter dan grafik
Meter menulis angkanya di atas batang. Grafik memakai garis 2px dan bidang 10% dengan warna gantungan VM, serta tanda merah saat container mati. Grafik VM juga bisa dibuka sebagai tabel.

### Log dan perintah
Bidang gelap hangat di kedua tampilan. Peringatan dan kesalahan memakai warna; kesalahan juga tebal, dan tingkatnya dibacakan pada tampilan log lengkap. Kotak perintah selalu punya tombol salin.

### Motion
Gerak menjelaskan perpindahan kunci atau perubahan keadaan. Gantungan berpindah antara kait di rel dan kepala halaman dengan View Transitions API selama 420ms, sedangkan halaman berganti selama 160ms. Perubahan tombol 160ms, dialog naik 220ms, isi meter 400ms, semuanya dengan `cubic-bezier(0.16, 1, 0.3, 1)`. Di HP tidak ada rel, jadi hanya chip yang muncul dan hilang.

**The Batas Waktu Rule.** Izin habis tepat pada batas waktunya, bukan setelah animasi. `has()` di `src/stores/access.ts` membandingkan waktu lebih dulu, terpisah dari gerak gantungan kembali.

**The Gerak Boleh Hilang Rule.** Saat pengguna meminta gerak dikurangi, perpindahan gantungan dilewati dan perubahan tetap langsung terjadi. Animasi serta transisi CSS lain juga dimatikan.

### Perintah dan Panduan
- Kotak perintah selalu menyebut VM tempat menjalankannya, kecuali judul di atasnya sudah menyebutnya.
- Setiap perintah ditemani "Cara menjalankan perintah ini" (`RunHelp`), atau berada di halaman Panduan yang langkahnya sudah terlihat.
- Batas yang hanya bisa diubah di VM tidak pernah menjadi jalan buntu. Pesannya diberi tautan ke tugas yang tepat di Panduan, misalnya `/guide?vm=vm-2&mode=terminal#mode`.
- Tugas di Panduan dinamai menurut tujuan orang, bukan nama perintahnya, dan ditutup dengan tanda berhasil.
- Semua perintah ditulis di `src/lib/command.ts`.

## Do's and Don'ts

### Do:
- **Do** pakai `brass` (#f4c430) dengan teks `on-brass` (#10231e) saat akses terbuka atau sedang dibuka.
- **Do** tampilkan gantungan bersama nama VM, dengan warna dan bentuk yang sama di semua halaman.
- **Do** tulis keadaan dengan kata di samping warna atau ikonnya.
- **Do** pakai `stoppedOnPurpose` sebelum memberi warna merah pada container yang mati.
- **Do** tulis waktu data terakhir dan redupkan angkanya saat VM terputus.
- **Do** ubah tabel VM, tabel container, dan tabel audit menjadi daftar dengan `@container`.
- **Do** isi nilai terang dan gelap untuk setiap warna bidang atau teks baru yang perlu berbeda.
- **Do** periksa garis fokus terhadap bidang tepat di belakangnya, minimal 3:1.

### Don't:
- **Don't** pakai kuningan untuk hiasan, promosi, peringatan, atau tombol biasa.
- **Don't** pakai warna gantungan untuk menyatakan sehat atau rusak.
- **Don't** tampilkan container yang sengaja dihentikan dengan `crit` atau `crit-bg`.
- **Don't** menunggu animasi selesai untuk mencabut izin.
- **Don't** susun ringkasan sebagai deretan kartu angka yang sama besar.
- **Don't** beri bayangan menyebar pada panel di dalam alur halaman.
- **Don't** tampilkan data yang tidak diketahui sebagai nol atau sehat.
