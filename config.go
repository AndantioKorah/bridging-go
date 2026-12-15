package main

// =============================================================================
// config.go
// -----------------------------------------------------------------------------
// File ini bertugas MEMBACA PENGATURAN aplikasi.
//
// Semua pengaturan (port, database, kunci keamanan, dll.) TIDAK ditulis di
// dalam kode, melainkan dibaca dari file bernama ".env" yang ada di folder
// yang sama dengan aplikasi. Tujuannya:
//   1. Password tidak ikut tersimpan di GitHub.
//   2. Kalau mau ganti pengaturan, cukup edit file .env lalu restart aplikasi,
//      TANPA perlu compile ulang.
//
// Contoh isi file .env bisa dilihat di file ".env.example".
// =============================================================================

import (
	"bufio"
	"fmt"
	"os"
	"strconv"
	"strings"
	"time"
)

// Config menampung semua pengaturan aplikasi dalam satu wadah.
type Config struct {
	// --- Server ---
	ListenAddr string // alamat yang didengarkan, contoh "127.0.0.1:8080"

	// --- Database (untuk menyimpan log ke tabel t_log_tte) ---
	DBEnabled bool   // true = log disimpan ke database
	DBHost    string // contoh "localhost"
	DBPort    string // contoh "3306"
	DBUser    string // contoh "root"
	DBPass    string // password database
	DBName    string // contoh "db_bridging"
	DBSocket  string // contoh "/var/run/mysqld/mysqld.sock" (kalau diisi, DB_HOST/DB_PORT diabaikan)

	// --- Perilaku penerusan (forward) ke server TTE ---
	ForwardTimeout time.Duration // batas waktu menunggu server TTE (PHP: 50 detik)
	MaxBodyBytes   int64         // ukuran maksimal request yang diterima

	// Berapa kali hasil dari server TTE di-json_encode sebelum dikirim balik.
	// Versi PHP melakukannya 2 kali (lihat penjelasan di handler.go).
	ResponseEncodeTimes int

	// Versi PHP selalu mengawali jawaban dengan 1 baris baru ("\n").
	// true = ditiru (bawaan). Lihat penjelasan di handler.go.
	ResponseLeadingNewline bool

	// --- Server TTE untuk endpoint /go/ws/tte/sign-pdf-nik-pass -----------
	// Di versi PHP, endpoint ini memakai kredensial & alamat dari config
	// (bukan dari pemanggil). Lihat TteLib.php.
	TTEState string // "DEV" atau "PROD"
	TTEURL   string // alamat server TTE, diakhiri "/", contoh "103.186.201.237/"
	TTEUser  string // username Basic Auth ke server TTE
	TTEPass  string // password Basic Auth ke server TTE
	// Khusus mode DEV: nik & passphrase dipaksa memakai nilai ini
	// (menimpa yang dikirim pemanggil), persis seperti versi PHP.
	TTENikDev  string
	TTEPassDev string

	// --- Pengamanan (OPSIONAL, bawaan: MATI agar sama persis dengan PHP) ---
	AllowedTargetHosts []string // daftar host tujuan yang diizinkan; kosong = semua boleh
	APIKey             string   // kunci rahasia; kosong = tidak dicek

	// Pembatasan IP pemanggil (padanan checkAllowedIps di versi PHP).
	// Aktif hanya kalau ClientCheckEnabled=true. Lihat security.go.
	ClientCheckEnabled bool
	AllowedClients     []string // contoh: "203.175.10.90/siladen", "192.168.1.0/24"
}

// LoadConfig membaca file .env (kalau ada), lalu mengisi Config.
// Nilai dari environment variable sistem akan MENGALAHKAN isi file .env.
func LoadConfig(envFile string) (*Config, error) {
	if err := loadDotEnv(envFile); err != nil {
		return nil, err
	}

	cfg := &Config{
		ListenAddr: getEnv("APP_LISTEN", "127.0.0.1:8080"),

		DBEnabled: getEnvBool("DB_ENABLED", true),
		DBHost:    getEnv("DB_HOST", "localhost"),
		DBPort:    getEnv("DB_PORT", "3306"),
		DBUser:    getEnv("DB_USER", "root"),
		DBPass:    getEnv("DB_PASS", ""),
		DBName:    getEnv("DB_NAME", "db_bridging"),
		DBSocket:  strings.TrimSpace(getEnv("DB_SOCKET", "")),

		ForwardTimeout:         time.Duration(getEnvInt("FORWARD_TIMEOUT_SECONDS", 50)) * time.Second,
		MaxBodyBytes:           int64(getEnvInt("MAX_BODY_MB", 50)) * 1024 * 1024,
		ResponseEncodeTimes:    getEnvInt("RESPONSE_ENCODE_TIMES", 2),
		ResponseLeadingNewline: getEnvBool("RESPONSE_LEADING_NEWLINE", true),

		AllowedTargetHosts: splitList(getEnv("ALLOWED_TARGET_HOSTS", "")),
		APIKey:             strings.TrimSpace(getEnv("API_KEY", "")),

		ClientCheckEnabled: getEnvBool("CLIENT_CHECK_ENABLED", false),
		AllowedClients:     splitListRaw(getEnv("ALLOWED_CLIENTS", "")),
	}

	// Pilih alamat & kredensial server TTE sesuai mode (DEV/PROD).
	cfg.TTEState = strings.ToUpper(strings.TrimSpace(getEnv("TTE_STATE", "DEV")))
	if cfg.TTEState == "PROD" {
		cfg.TTEURL = getEnv("TTE_PROD_URL", "")
		cfg.TTEUser = getEnv("TTE_PROD_USERNAME", "")
		cfg.TTEPass = getEnv("TTE_PROD_PASSWORD", "")
	} else {
		cfg.TTEURL = getEnv("TTE_DEV_URL", "")
		cfg.TTEUser = getEnv("TTE_DEV_USERNAME", "")
		cfg.TTEPass = getEnv("TTE_DEV_PASSWORD", "")
	}
	cfg.TTENikDev = getEnv("TTE_NIK_DEV", "")
	cfg.TTEPassDev = getEnv("TTE_PASS_DEV", "")

	if cfg.ResponseEncodeTimes < 0 {
		return nil, fmt.Errorf("RESPONSE_ENCODE_TIMES tidak boleh negatif")
	}
	return cfg, nil
}

// loadDotEnv membaca file .env baris per baris.
// Format setiap baris:  NAMA=nilai
// Baris kosong dan baris yang diawali tanda # (komentar) diabaikan.
func loadDotEnv(path string) error {
	f, err := os.Open(path)
	if err != nil {
		if os.IsNotExist(err) {
			return nil // file .env tidak wajib ada; pakai nilai bawaan
		}
		return fmt.Errorf("gagal membuka %s: %w", path, err)
	}
	defer f.Close()

	scanner := bufio.NewScanner(f)
	lineNo := 0
	for scanner.Scan() {
		lineNo++
		line := strings.TrimSpace(scanner.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			return fmt.Errorf("%s baris %d: format harus NAMA=nilai", path, lineNo)
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		// Hapus tanda kutip pembungkus, contoh: DB_PASS="rahasia" -> rahasia
		if len(value) >= 2 && (value[0] == '"' || value[0] == '\'') && value[len(value)-1] == value[0] {
			value = value[1 : len(value)-1]
		}
		// Environment variable sistem lebih diutamakan daripada isi file .env
		if _, exists := os.LookupEnv(key); !exists {
			os.Setenv(key, value)
		}
	}
	return scanner.Err()
}

func getEnv(key, def string) string {
	if v, ok := os.LookupEnv(key); ok {
		return v
	}
	return def
}

func getEnvInt(key string, def int) int {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	n, err := strconv.Atoi(strings.TrimSpace(v))
	if err != nil {
		return def
	}
	return n
}

func getEnvBool(key string, def bool) bool {
	v, ok := os.LookupEnv(key)
	if !ok || strings.TrimSpace(v) == "" {
		return def
	}
	switch strings.ToLower(strings.TrimSpace(v)) {
	case "1", "true", "yes", "ya", "on":
		return true
	case "0", "false", "no", "tidak", "off":
		return false
	}
	return def
}

// splitList mengubah "a, b ,c" menjadi ["a","b","c"] (semua huruf kecil).
func splitList(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.ToLower(strings.TrimSpace(part))
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}

// splitListRaw sama seperti splitList tetapi TIDAK mengubah huruf besar/kecil.
// Dipakai untuk daftar IP/aturan klien, yang pencocokannya diatur sendiri
// di security.go (bagian nama aplikasi yang di-lowercase, IP yang dicocokkan apa adanya).
func splitListRaw(s string) []string {
	var out []string
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part != "" {
			out = append(out, part)
		}
	}
	return out
}
