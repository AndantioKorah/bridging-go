# bridging-go

Versi **Go** dari backend repo [bridging](https://github.com/AndantioKorah/bridging) (CodeIgniter/PHP).

## Daftar isi

1. [Apa yang dikerjakan aplikasi ini?](#1-apa-yang-dikerjakan-aplikasi-ini)
2. [Isi folder](#2-isi-folder)
3. [Persiapan sebelum deploy](#3-persiapan-sebelum-deploy)
4. [Langkah deploy (sampai jalan)](#4-langkah-deploy-sampai-jalan)
5. [Kalau ada masalah: kembali ke PHP (rollback)](#5-kalau-ada-masalah-kembali-ke-php-rollback)
6. [Perintah sehari-hari](#6-perintah-sehari-hari)
7. [Mengaktifkan Pengamanan (opsional)](#7-mengaktifkan-pengamanan-opsional)
8. [Mengatasi error yang umum](#8-mengatasi-error-yang-umum)
9. [Catatan kesamaan dengan versi PHP](#9-catatan-kesamaan-dengan-versi-php)
10. [Untuk pengembang (mengubah kode)](#10-untuk-pengembang-mengubah-kode)

---

## 1. Apa yang dikerjakan aplikasi ini?

Di repo PHP, satu-satunya backend yang benar-benar bekerja adalah endpoint
dua endpoint di `ws/C_Tte.php`. Aplikasi ini adalah penggantinya, dan
**perilakunya dibuat sama persis**.

### Alamat versi Go berbeda dengan versi PHP

| Fungsi | PHP (lama) | **Go (baru)** |
|---|---|---|
| Teruskan request apa adanya (`fetch`) | `POST /ws/tte` | **`POST /go/ws/tte`** |
| Tanda tangan PDF pakai NIK+passphrase | `POST /ws/tte/sign-pdf-nik-pass` | **`POST /go/ws/tte/sign-pdf-nik-pass`** |

Karena alamatnya berbeda (semua diberi awalan `/go/`), **kedua versi bisa
berjalan berdampingan**. Versi PHP tidak diubah sama sekali. Aplikasi pemanggil
yang ingin memakai versi Go cukup mengganti awalan alamatnya menjadi `/go/`.
Isi request dan format jawabannya sama persis.

```
Aplikasi pemanggil ──POST /go/ws/tte...──▶ Nginx ──▶ bridging-go ──▶ Server TTE
                                                    │
                                                    └──▶ simpan log ke tabel t_log_tte
```

**Endpoint 1 — `/go/ws/tte` (fetch):**
1. Menerima `url`, `data`, `method`, `username`, `password` (format JSON atau form).
2. Meneruskan `data` sebagai JSON ke `url` dengan Basic Auth (batas waktu 50 detik).
3. Menyimpan log ke tabel `t_log_tte`.
4. Mengembalikan jawaban server TTE (di-encode dua kali, sama persis dengan PHP).

**Endpoint 2 — `/go/ws/tte/sign-pdf-nik-pass`:**
1. Menerima isi dokumen yang akan ditandatangani (mis. `file`, `signatureProperties`).
2. Alamat server TTE, username, dan password diambil dari **pengaturan** (`.env`),
   bukan dari pemanggil. URL tujuan selalu `<TTE_URL>api/v2/sign/pdf`.
3. Dalam mode **DEV**, `nik` dan `passphrase` dipaksa memakai nilai dari `.env`
   (menimpa kiriman pemanggil). Dalam mode **PROD**, nilai dari pemanggil dipakai.
4. Menyimpan log, lalu mengembalikan jawaban server TTE (di-encode **sekali**).

> **Sudah diuji:** aplikasi PHP asli (dari commit terbaru repo) dan versi Go
> dijalankan berdampingan, lalu diberi puluhan skenario request yang sama pada
> **kedua endpoint** (JSON, form, multipart, tanpa URL, server TTE mati, error 500,
> redirect, GET, mode DEV/PROD, penolakan IP, dll.). **Semua jawaban identik byte
> per byte**, termasuk data yang diterima server TTE, isi kolom log, dan jawaban 403.

---

## 2. Isi folder

| File / folder | Kegunaan |
|---|---|
| `dist/bridging-go-linux-amd64` | **Program siap pakai** untuk server Intel/AMD (paling umum) |
| `dist/bridging-go-linux-arm64` | Program siap pakai untuk server ARM |
| `.env.example` | Contoh file pengaturan (port, database, keamanan) |
| `deploy/bridging-go.service` | Pengatur agar aplikasi jalan otomatis (systemd) |
| `deploy/nginx-bridging-go.conf` | Potongan konfigurasi Nginx |
| `*.go` | Kode sumber (semua sudah diberi komentar penjelasan) |
| `app_test.go`, `testdata/` | Pengujian otomatis |
| `vendor/` | Library pendukung (supaya bisa di-build tanpa internet) |
| `build.sh` | Skrip untuk membuat ulang program setelah kode diubah |

Anda **tidak perlu menginstal Go di server.** Cukup upload satu file program dari folder `dist/`.

---

## 3. Persiapan sebelum deploy

Yang dibutuhkan:
- **WinSCP** (untuk upload file) dan **PuTTY** (untuk menjalankan perintah).
  Di WinSCP, PuTTY dibuka lewat menu **Commands → Open in PuTTY** (Ctrl+P).
- Akun server yang bisa memakai `sudo`.

### 3.1 Cek jenis prosesor server

Di PuTTY, jalankan:

```bash
uname -m
```

| Hasil | File yang dipakai |
|---|---|
| `x86_64` | `dist/bridging-go-linux-amd64` |
| `aarch64` | `dist/bridging-go-linux-arm64` |

### 3.2 Cek port 8080 belum dipakai

```bash
sudo ss -ltnp | grep ':8080 '
```

- **Tidak ada hasil**: aman, lanjutkan.
- **Ada hasil**: port 8080 sudah dipakai program lain. Pilih port lain, misalnya 8081.
  Nanti ganti `8080` menjadi `8081` di **dua tempat**: `APP_LISTEN` di file `.env`
  dan `proxy_pass` di konfigurasi Nginx.

### 3.3 Catat pengaturan database

Buka `application/config/database.php` di aplikasi PHP, lalu catat isi
`$hostname`, `$username`, `$password`, dan `$database`. Nilai-nilai itu akan dipakai di file `.env`.

---

## 4. Langkah deploy (sampai jalan)

> 💡 **Cara membaca perintah:** setiap kotak abu-abu berisi perintah yang
> diketik atau ditempel di PuTTY, lalu tekan **Enter**. Untuk menempel di
> PuTTY, cukup **klik kanan**. Baris yang diawali `#` hanya penjelasan dan
> boleh ikut ditempel karena tidak dijalankan.

### Langkah 1 — Siapkan file `.env` di komputer Anda

1. Salin file `.env.example`, lalu ganti namanya menjadi `.env`.
2. Buka `.env` dengan Notepad dan sesuaikan bagian database (samakan dengan
   `application/config/database.php` grup `main` di versi PHP):
   ```
   DB_HOST=localhost
   DB_USER=adminbkpsdm
   DB_PASS=password_database_anda
   DB_NAME=bkpsdmbridge
   ```
3. Isi bagian **SERVER TTE** (nilai rahasia; di versi PHP ini ada di
   `application/config/credentials.php`). Minimal isi sesuai mode yang dipakai:
   ```
   TTE_STATE=DEV
   TTE_DEV_URL=103.186.201.237/
   TTE_DEV_USERNAME=esign
   TTE_DEV_PASSWORD=password_tte
   TTE_NIK_DEV=nik_untuk_dev
   TTE_PASS_DEV=passphrase_untuk_dev
   ```
   Bagian ini hanya dipakai endpoint `sign-pdf-nik-pass`. Kalau Anda hanya
   memakai endpoint `/go/ws/tte` (fetch), bagian ini boleh dibiarkan kosong.
4. Biarkan bagian **PEMBATASAN IP** dan **PENGAMANAN** tetap seperti bawaannya
   dulu. Setelah versi Go berjalan, aktifkan bagian 7.1 agar sama dengan PHP.

### Langkah 2 — Upload file lewat WinSCP

1. Login ke server dengan WinSCP.
2. Di panel kanan (server), masuk ke folder home Anda, misalnya `/home/namauser/`.
3. Buat folder baru bernama `bridging-go-upload` (klik kanan → **New → Directory**).
4. Upload 4 file ini ke folder tersebut:
   - `dist/bridging-go-linux-amd64` (atau `arm64`, sesuai Langkah 3.1)
   - `.env`
   - `deploy/bridging-go.service`
   - `deploy/nginx-bridging-go.conf`

> File `.env` diawali titik, jadi di Linux dianggap file tersembunyi. Kalau
> tidak terlihat di WinSCP, tekan **Ctrl+Alt+H** untuk menampilkan file tersembunyi.

### Langkah 3 — Pindahkan file ke tempatnya (PuTTY)

Buka PuTTY (Ctrl+P dari WinSCP), lalu jalankan:

```bash
# Masuk ke folder upload
cd ~/bridging-go-upload

# Buat folder aplikasi
sudo mkdir -p /opt/bridging-go

# Salin program dan beri nama "bridging-go"
# (ganti amd64 menjadi arm64 kalau hasil "uname -m" Anda aarch64)
sudo cp bridging-go-linux-amd64 /opt/bridging-go/bridging-go

# Salin file pengaturan
sudo cp .env /opt/bridging-go/.env

# Hapus karakter "enter ala Windows" (\r) yang mungkin terbawa dari Notepad
sudo sed -i 's/\r$//' /opt/bridging-go/.env bridging-go.service nginx-bridging-go.conf

# Izinkan program dijalankan
sudo chmod 755 /opt/bridging-go/bridging-go

# Folder ini milik user www-data (user yang menjalankan aplikasi)
sudo chown -R www-data:www-data /opt/bridging-go

# .env berisi password, jadi hanya pemiliknya yang boleh membaca
sudo chmod 600 /opt/bridging-go/.env
```

Pastikan programnya bisa jalan:

```bash
/opt/bridging-go/bridging-go -version
```

Kalau muncul `bridging-go versi 1.0.0`, berarti berhasil. Kalau muncul
`cannot execute binary file` atau `Exec format error`, berarti file yang
diupload tidak sesuai jenis prosesor. Ulangi dengan file yang benar (lihat 3.1).

### Langkah 4 — Coba jalankan sekali secara manual

Langkah ini untuk memastikan pengaturan `.env` sudah benar sebelum dijadikan layanan.

```bash
sudo -u www-data /opt/bridging-go/bridging-go -env /opt/bridging-go/.env
```

Hasil yang benar kira-kira seperti ini:

```
Terhubung ke database db_bridging di localhost:3306
bridging-go 1.0.0 berjalan di http://127.0.0.1:8080
Pengamanan API key: mati | Pembatasan host tujuan: mati
```

- Kalau muncul **PERINGATAN: belum bisa terhubung ke database**, cek pengaturan
  database di `.env` (lihat [bagian 8](#8-mengatasi-error-yang-umum)). Aplikasi
  tetap bisa jalan, hanya log-nya yang tidak tersimpan.
- Tekan **Ctrl+C** untuk menghentikannya.

### Langkah 5 — Jadikan layanan otomatis (systemd)

```bash
# Pasang file layanan
sudo cp ~/bridging-go-upload/bridging-go.service /etc/systemd/system/bridging-go.service

# Beri tahu systemd ada layanan baru
sudo systemctl daemon-reload

# Nyalakan sekarang + otomatis saat server restart
sudo systemctl enable --now bridging-go

# Lihat statusnya
sudo systemctl status bridging-go --no-pager
```

Status yang benar memuat tulisan hijau **`active (running)`**.

### Langkah 6 — Uji aplikasi Go langsung (Nginx belum diubah)

```bash
# 1) Cek aplikasi hidup. Harus menjawab: OK
curl -s http://127.0.0.1:8080/health; echo
```

Lalu bandingkan jawaban PHP dan Go memakai request yang **aman**. Request ini
sengaja diarahkan ke alamat yang pasti gagal, jadi tidak menyentuh server TTE sungguhan:

```bash
# 2) Jawaban versi PHP (lewat Nginx, seperti biasa)
curl -s -X POST http://127.0.0.1/ws/tte -H 'Content-Type: application/json' \
     -d '{"url":"127.0.0.1:1/tes","data":{"a":"b"}}'; echo

# 3) Jawaban versi Go (perhatikan alamatnya: /go/ws/tte)
curl -s -X POST http://127.0.0.1:8080/go/ws/tte -H 'Content-Type: application/json' \
     -d '{"url":"127.0.0.1:1/tes","data":{"a":"b"}}'; echo
```

Keduanya seharusnya menjawab teks yang sama, seperti ini (angka `ms` boleh berbeda):

```
"\"Failed to connect to 127.0.0.1 port 1 after 0 ms: Couldn't connect to server\""
```

> Kalau aplikasi PHP Anda di subfolder `/bridging/`, ganti alamat di perintah
> nomor 2 menjadi `http://127.0.0.1/bridging/ws/tte`.

Cek juga log-nya masuk ke database (opsional):

```bash
mysql -u root -p db_bridging -e "SELECT * FROM t_log_tte ORDER BY 1 DESC LIMIT 2\\G"
```

### Langkah 7 — Buka alamat `/go/` lewat Nginx

Pada langkah ini, semua alamat yang diawali `/go/` diteruskan ke aplikasi Go.
Alamat lain, termasuk `/ws/tte` milik PHP, **tetap dilayani PHP** seperti biasa.

```bash
# Buat cadangan konfigurasi Nginx dulu (PENTING untuk rollback)
sudo cp /etc/nginx/sites-available/default /etc/nginx/sites-available/default.bak-sebelum-go

# Lihat isi potongan konfigurasi yang akan ditempel
cat ~/bridging-go-upload/nginx-bridging-go.conf

# Buka konfigurasi Nginx dengan editor nano
sudo nano /etc/nginx/sites-available/default
```

Di dalam nano:
1. Gunakan tombol panah untuk turun sampai **tepat di atas** baris `location ~ \.php$ {`.
2. Tempel blok **PILIHAN A** dari file `nginx-bridging-go.conf` (klik kanan untuk menempel).
   Pakai **PILIHAN B** kalau aplikasi PHP Anda ada di subfolder `/bridging/`.
3. Simpan dengan **Ctrl+O** lalu **Enter**, kemudian keluar dengan **Ctrl+X**.

Hasilnya kira-kira seperti ini:

```nginx
    location / {
         try_files $uri $uri/ /index.php$is_args$args;
    }

    location ^~ /go/ {                                     # ← blok baru
        proxy_pass http://127.0.0.1:8080;
        ...
    }

    location ~ \.php$ {
        ...
```

Lalu periksa dan terapkan:

```bash
# Periksa penulisan konfigurasi. Harus muncul: "syntax is ok" dan "test is successful"
sudo nginx -t

# Terapkan tanpa mematikan server
sudo systemctl reload nginx
```

> ⚠️ Kalau `nginx -t` menampilkan error, **jangan** jalankan reload. Buka lagi
> dengan nano dan perbaiki, atau kembalikan cadangannya (lihat [bagian 5](#5-kalau-ada-masalah-kembali-ke-php-rollback)).

### Langkah 8 — Pastikan request lewat Nginx sampai ke Go

```bash
# Kirim request uji lewat Nginx ke alamat versi Go
curl -s -X POST http://127.0.0.1/go/ws/tte -H 'Content-Type: application/json' \
     -d '{"url":"127.0.0.1:1/tes","data":{"a":"b"}}'; echo

# Lihat 5 log terakhir aplikasi Go. Harus ada baris "POST /go/ws/tte -> 200"
sudo journalctl -u bridging-go -n 5 --no-pager
```

> Kalau aplikasi PHP Anda di subfolder `/bridging/` (Pilihan B), alamatnya
> menjadi `http://127.0.0.1/bridging/go/ws/tte`.

Kalau baris `POST /go/ws/tte -> 200` muncul, aplikasi Go sudah bisa dipakai 🎉.

### Langkah 9 — Arahkan aplikasi pemanggil ke versi Go

Di aplikasi yang memanggil bridging, ganti alamatnya:

```
SEBELUM : http://103.178.14.151/ws/tte
SESUDAH : http://103.178.14.151/go/ws/tte
```

Isi request dan cara membaca jawabannya **tidak perlu diubah**. Lakukan satu
proses tanda tangan sungguhan, lalu pantau log aplikasi Go:

```bash
sudo journalctl -u bridging-go -f      # tekan Ctrl+C untuk berhenti memantau
```

Setelah semuanya berjalan, folder upload boleh dihapus:

```bash
rm -rf ~/bridging-go-upload
```

---

## 5. Kalau ada masalah: kembali ke PHP (rollback)

Karena versi PHP tidak pernah diubah, cara kembali ke PHP paling mudah adalah
**mengembalikan alamat di aplikasi pemanggil** dari `/go/ws/tte` ke `/ws/tte`.
Perubahan ini langsung berlaku.

Kalau ingin menutup alamat `/go/` sepenuhnya, kembalikan juga cadangan konfigurasi Nginx:

```bash
sudo cp /etc/nginx/sites-available/default.bak-sebelum-go /etc/nginx/sites-available/default
sudo nginx -t && sudo systemctl reload nginx
```

Aplikasi Go boleh tetap menyala karena tidak mengganggu, atau matikan dengan:

```bash
sudo systemctl disable --now bridging-go
```

---

## 6. Perintah sehari-hari

| Keperluan | Perintah |
|---|---|
| Lihat status | `sudo systemctl status bridging-go --no-pager` |
| Lihat log terbaru | `sudo journalctl -u bridging-go -n 50 --no-pager` |
| Pantau log langsung | `sudo journalctl -u bridging-go -f` |
| Restart (misalnya setelah mengubah `.env`) | `sudo systemctl restart bridging-go` |
| Matikan | `sudo systemctl stop bridging-go` |
| Nyalakan | `sudo systemctl start bridging-go` |
| Ubah pengaturan | `sudo nano /opt/bridging-go/.env` lalu restart |

### Memperbarui ke versi program baru

1. Upload file program baru ke `~/bridging-go-upload/` lewat WinSCP.
2. Jalankan:
   ```bash
   sudo cp /opt/bridging-go/bridging-go /opt/bridging-go/bridging-go.lama   # cadangan
   sudo cp ~/bridging-go-upload/bridging-go-linux-amd64 /opt/bridging-go/bridging-go
   sudo chown www-data:www-data /opt/bridging-go/bridging-go
   sudo chmod 755 /opt/bridging-go/bridging-go
   sudo systemctl restart bridging-go
   sudo systemctl status bridging-go --no-pager
   ```
   Kalau versi baru bermasalah, kembalikan file `bridging-go.lama` dengan cara yang sama.

---

## 7. Mengaktifkan Pengamanan (opsional)

Secara bawaan pengamanan **mati**, supaya aplikasi langsung jalan. Di versi PHP,
pembatasan IP pemanggil (`checkAllowedIps`) justru **selalu aktif**. Kalau ingin
perilaku benar-benar sama dengan PHP, nyalakan bagian 7.1 di bawah.

Semua pengamanan bisa dinyalakan **sendiri-sendiri**.

### 7.1 Batasi IP pemanggil (`CLIENT_CHECK_ENABLED`) — padanan checkAllowedIps di PHP

Ini pengamanan utama dan yang paling disarankan. Hanya IP tertentu yang boleh
memakai bridging, dengan opsi mewajibkan header `X-Client-App`.

1. Buka `.env`:
   ```bash
   sudo nano /opt/bridging-go/.env
   ```
2. Nyalakan dan isi daftarnya:
   ```
   CLIENT_CHECK_ENABLED=true
   ALLOWED_CLIENTS=203.175.10.90/siladen
   ```
   Format tiap aturan (pisahkan koma):
   - `203.175.10.90` → IP tunggal
   - `192.168.1.0/24` → satu jaringan
   - `203.175.10.90/siladen` → IP tersebut **dan** pemanggil wajib mengirim header
     `X-Client-App: siladen`
3. **Kalau memakai bentuk `/siladen`, aplikasi pemanggil (SILADEN) harus mengirim
   header itu lebih dulu**, kalau tidak requestnya akan ditolak:
   ```php
   curl_setopt($ch, CURLOPT_HTTPHEADER, [
       'Content-Type: application/json',
       'X-Client-App: siladen',   // ← tambahkan
   ]);
   ```
4. Simpan, lalu restart dan uji:
   ```bash
   sudo systemctl restart bridging-go

   # IP Anda tidak terdaftar -> harus 403
   curl -s -i -X POST http://127.0.0.1:8080/go/ws/tte -d '{}' | head -1
   ```

Peringatan: kalau `CLIENT_CHECK_ENABLED=true` tetapi `ALLOWED_CLIENTS` **kosong**,
**semua** request ditolak (persis seperti versi PHP). Pastikan daftarnya terisi.

Catatan soal IP di belakang proxy: bridging membaca IP dari header `X-Real-IP`
yang dikirim Nginx (lihat konfigurasi di `deploy/`). Kalau server ada di belakang
Cloudflare/load balancer, pastikan Nginx mengisi `X-Real-IP` dengan IP asli.

### 7.2 Batasi host tujuan (`ALLOWED_TARGET_HOSTS`) — hanya untuk /go/ws/tte

Dengan pengamanan ini, `url` hanya boleh menuju server TTE Anda.

1. Buka pengaturan:
   ```bash
   sudo nano /opt/bridging-go/.env
   ```
2. Isi dengan IP server TTE (di `TteLib.php`: PROD `103.178.15.54`, DEV `103.186.201.237`):
   ```
   ALLOWED_TARGET_HOSTS=103.178.15.54,103.186.201.237
   ```
   Kalau ingin mengizinkan host hanya untuk port tertentu, tulis lengkap dengan
   port, misalnya `103.178.15.54:8443`.
3. Simpan (Ctrl+O, Enter, Ctrl+X), lalu restart:
   ```bash
   sudo systemctl restart bridging-go
   sudo journalctl -u bridging-go -n 3 --no-pager   # harus tertulis "Pembatasan host tujuan: AKTIF"
   ```
4. Uji. Request ke host lain harus ditolak dengan kode 403:
   ```bash
   curl -s -i -X POST http://127.0.0.1:8080/go/ws/tte -H 'Content-Type: application/json' \
        -d '{"url":"contoh.com/x","data":{}}' | head -1
   # Hasil: HTTP/1.1 403 Forbidden
   ```

### 7.3 Wajibkan API key (`API_KEY`) — aplikasi pemanggil harus diubah

Dengan pengamanan ini, hanya pemanggil yang tahu kunci rahasia yang bisa memakai bridging.

1. Buat kunci acak yang panjang:
   ```bash
   openssl rand -hex 32
   ```
   Salin hasilnya, misalnya `9f2c...e71a`.
2. **Ubah aplikasi pemanggil dulu**, supaya setiap request ke `/go/ws/tte` membawa header
   `X-API-Key`. Contoh kalau pemanggilnya PHP dengan curl:
   ```php
   curl_setopt($ch, CURLOPT_HTTPHEADER, [
       'Content-Type: application/json',
       'X-API-Key: 9f2c...e71a',          // ← tambahkan baris ini
   ]);
   ```
   Menambahkan header ini aman dilakukan lebih dulu, karena selama `API_KEY`
   masih kosong, header tersebut diabaikan.
3. Isi kunci yang sama di server:
   ```bash
   sudo nano /opt/bridging-go/.env
   ```
   ```
   API_KEY=9f2c...e71a
   ```
4. Restart dan uji:
   ```bash
   sudo systemctl restart bridging-go

   # Tanpa kunci → harus ditolak (403)
   curl -s -i -X POST http://127.0.0.1:8080/go/ws/tte -H 'Content-Type: application/json' -d '{}' | head -1

   # Dengan kunci → diterima (200)
   curl -s -i -X POST http://127.0.0.1:8080/go/ws/tte -H 'Content-Type: application/json' \
        -H 'X-API-Key: 9f2c...e71a' -d '{}' | head -1
   ```

Untuk mematikan lagi pengamanan mana pun, kosongkan nilainya di `.env` lalu restart.

---

## 8. Mengatasi error yang umum

| Gejala | Penyebab | Solusi |
|---|---|---|
| Browser/curl ke `/go/ws/tte` menampilkan **502 Bad Gateway** | Aplikasi Go tidak berjalan | `sudo systemctl status bridging-go`, lalu lihat log dengan `journalctl` |
| Request ke `/go/ws/tte` malah dijawab halaman 404 CodeIgniter | Blok `location ^~ /go/` belum ditambahkan/di-reload di Nginx, atau letaknya salah | Ulangi Langkah 7 |
| Log: `bind: address already in use` | Port dipakai program lain | Ganti port di `.env` **dan** di Nginx (lihat 3.2) |
| Log: `PERINGATAN: belum bisa terhubung ke database ... Access denied` | User/password DB salah, atau user `root` MySQL di Ubuntu hanya bisa login lewat socket oleh user Linux root | Buat user database khusus (lihat di bawah) |
| Log: `GAGAL menyimpan log ke t_log_tte: ... doesn't exist` | Tabel belum ada | Buat tabel (lihat di bawah) |
| `Exec format error` | Salah memilih file amd64/arm64 | Lihat 3.1 |
| `Permission denied` saat menjalankan program | Belum diberi izin jalan | `sudo chmod 755 /opt/bridging-go/bridging-go` |
| Status `failed`, log: `Gagal membaca pengaturan` | Format `.env` salah | Setiap baris harus `NAMA=nilai`. Jalankan `sudo sed -i 's/\r$//' /opt/bridging-go/.env` |

### Membuat user database khusus (disarankan)

Masuk ke MySQL:

```bash
sudo mysql
```

Lalu jalankan (ganti `PasswordKuat123!`):

```sql
CREATE USER IF NOT EXISTS 'bridging'@'localhost' IDENTIFIED BY 'PasswordKuat123!';
GRANT SELECT, INSERT ON bkpsdmbridge.* TO 'bridging'@'localhost';
FLUSH PRIVILEGES;
EXIT;
```

Kemudian ubah `.env` menjadi `DB_USER=bridging` dan `DB_PASS=PasswordKuat123!`, lalu restart.

### Membuat tabel `t_log_tte` (hanya kalau belum ada)

```sql
CREATE TABLE IF NOT EXISTS bkpsdmbridge.t_log_tte (
  id           BIGINT AUTO_INCREMENT PRIMARY KEY,
  request      LONGTEXT,
  response     LONGTEXT,
  url          TEXT,
  url_bridging TEXT,
  state        VARCHAR(10),
  created_at   TIMESTAMP DEFAULT CURRENT_TIMESTAMP
);
```

### Tabel sudah ada, tapi belum punya kolom `url_bridging` / `state`

Versi terbaru menambah dua kolom. Kalau tabel lama belum punya, tambahkan:

```sql
ALTER TABLE bkpsdmbridge.t_log_tte ADD COLUMN url_bridging TEXT NULL;
ALTER TABLE bkpsdmbridge.t_log_tte ADD COLUMN state VARCHAR(10) NULL;
```

Tanpa kolom ini, penyimpanan log akan gagal dengan pesan `Unknown column 'url_bridging'`.
Catatan: kolom `url_bridging` dari versi Go berisi alamat Go (mis.
`go/ws/tte/sign-pdf-nik-pass`), sedangkan dari PHP berisi `ws/tte/sign-pdf-nik-pass`.
Ini memudahkan membedakan log mana yang datang dari versi Go.

---

## 9. Catatan kesamaan dengan versi PHP

**Perbedaan yang disengaja: alamatnya.** Versi Go memakai awalan `/go/`
(`/go/ws/tte` dan `/go/ws/tte/sign-pdf-nik-pass`), sedangkan versi PHP memakai
`/ws/tte` dan `/ws/tte/sign-pdf-nik-pass`. Versi Go juga tidak melayani alamat
lama PHP (`/ws/C_Tte/fetch`, `/index.php/ws/tte`). Alamat ini bisa diganti di
konstanta `tteRoute` dan `signPdfRoute` di `handler.go`.

Selain alamat, hal-hal berikut **sengaja ditiru**. Semuanya sudah dicek langsung dengan aplikasi PHP asli:

- **Endpoint `/go/ws/tte` (fetch): jawaban di-`json_encode` dua kali.** Yang pertama oleh
  controller, yang kedua oleh library RestServer. Untuk mendapatkan jawaban asli server
  TTE, pemanggil perlu `json_decode` dua kali. Pengaturannya: `RESPONSE_ENCODE_TIMES=2`.
- **Endpoint `/go/ws/tte/sign-pdf-nik-pass`: jawaban di-`json_decode` lalu `json_encode`
  SEKALI** (`$this->response(json_decode($response), 200)` di PHP). Kalau jawaban server
  TTE bukan JSON yang sah (mis. pesan error koneksi), hasilnya menjadi `null`.
- **Jawaban diawali satu baris baru.** Penyebabnya, `index.php` di repo PHP diawali baris kosong.
  Pengaturannya: `RESPONSE_LEADING_NEWLINE`.
- **Request selain POST menghasilkan error 500 berisi kosong.** Penyebabnya bug di library RestServer.
- **URL tanpa `http://` dianggap `http://`.** Redirect tidak diikuti, sertifikat SSL tidak dicek,
  dan Basic Auth selalu dikirim, walaupun username dan password kosong.
- **Isi `data` di-encode dengan aturan PHP.** Contohnya: `{}` menjadi `[]`, `100.0` menjadi `100`,
  huruf `é` menjadi `é`, dan `/` tidak di-escape.
- **Kalau koneksi gagal, yang dikembalikan adalah pesan error ala curl**, misalnya
  `Failed to connect to ... Couldn't connect to server`.

Perbedaan kecil yang tersisa:
- **Pesan error koneksi.** Teks pesan error curl di PHP bergantung pada versi libcurl di server,
  jadi kalimatnya bisa sedikit berbeda untuk kasus yang jarang terjadi.
- **Batas ukuran request.** PHP dibatasi `post_max_size` (bawaan 8 MB). Go memakai `MAX_BODY_MB`
  (bawaan 50 MB), dan Nginx Anda membatasi 20 MB.
- **Format jawaban lain.** Versi PHP secara teori bisa menjawab dalam format XML/CSV kalau
  pemanggil memintanya lewat header `Accept`. Versi Go selalu menjawab JSON.

---

## 10. Untuk pengembang (mengubah kode)

Struktur kode:

| File | Isi |
|---|---|
| `main.go` | Titik awal: membaca pengaturan, menyalakan server |
| `config.go` | Membaca file `.env` |
| `handler.go` | Pengganti `C_Tte::fetch_post()` dan `signPdfNikPass_post()` |
| `forward.go` | Pengganti `TteLib::postCurl()` |
| `dblog.go` | Menyimpan log ke `t_log_tte` |
| `security.go` | Pembatasan IP pemanggil (checkAllowedIps) + API key & host tujuan |
| `phpjson.go` | Meniru `json_encode`/`json_decode` milik PHP |
| `formparse.go` | Meniru cara PHP membaca form (`data[nik]=...`) |

Perintah:

```bash
go test ./...          # jalankan semua pengujian
./build.sh 1.0.1       # buat program baru di folder dist/

# Buat ulang "kunci jawaban" dari PHP asli (butuh PHP terpasang)
php testdata/generate_fixtures.php > testdata/php_fixtures.json
```
