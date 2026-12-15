package main

// =============================================================================
// dblog.go
// -----------------------------------------------------------------------------
// File ini MENYIMPAN LOG ke tabel t_log_tte di database MySQL.
//
// Sama seperti saveLog() di TteLib.php, yang disimpan ada 5 kolom:
//   - request      : JSON yang dikirim ke server TTE
//   - response     : jawaban dari server TTE (atau pesan error)
//   - url          : alamat server TTE yang dituju
//   - url_bridging  : endpoint bridging yang di-hit (padanan uri_string() di PHP)
//   - state         : "DEV" / "PROD" sesuai pengaturan
//
// Kalau database sedang bermasalah, aplikasi TIDAK berhenti. Request tetap
// diteruskan ke server TTE, hanya log-nya yang tidak tersimpan (dan errornya
// ditulis ke log aplikasi, bisa dilihat dengan: journalctl -u bridging-go).
// =============================================================================

import (
	"context"
	"database/sql"
	"fmt"
	"log"
	"time"

	_ "github.com/go-sql-driver/mysql" // driver MySQL
)

// LogEntry = satu baris log yang akan disimpan ke t_log_tte.
type LogEntry struct {
	Request     string // JSON yang dikirim ke server TTE
	Response    string // jawaban server TTE / pesan error
	URL         string // alamat server TTE yang dituju
	URLBridging string // endpoint bridging yang di-hit (padanan uri_string())
	State       string // "DEV" / "PROD"
}

// LogStore = tempat menyimpan log. Bisa database sungguhan, bisa juga kosong
// (kalau DB_ENABLED=false di file .env).
type LogStore interface {
	SaveTTELog(ctx context.Context, entry LogEntry)
	Close() error
}

// ---------------------------------------------------------------------------
// Versi MySQL
// ---------------------------------------------------------------------------

type mysqlLogStore struct {
	db *sql.DB
}

// NewMySQLLogStore membuka koneksi ke MySQL berdasarkan pengaturan di .env.
func NewMySQLLogStore(cfg *Config) (LogStore, error) {
	// Format alamat koneksi MySQL untuk Go:
	//   lewat jaringan : user:password@tcp(host:port)/nama_database?pengaturan
	//   lewat socket   : user:password@unix(/path/mysqld.sock)/nama_database?pengaturan
	// Catatan: PHP dengan hostname 'localhost' sebenarnya memakai SOCKET.
	// Kalau ingin sama persis, isi DB_SOCKET di file .env.
	address := fmt.Sprintf("tcp(%s:%s)", cfg.DBHost, cfg.DBPort)
	where := cfg.DBHost + ":" + cfg.DBPort
	if cfg.DBSocket != "" {
		address = fmt.Sprintf("unix(%s)", cfg.DBSocket)
		where = cfg.DBSocket
	}
	dsn := fmt.Sprintf("%s:%s@%s/%s?charset=utf8mb4,utf8&parseTime=true&loc=Local&timeout=5s",
		cfg.DBUser, cfg.DBPass, address, cfg.DBName)

	db, err := sql.Open("mysql", dsn)
	if err != nil {
		return nil, err
	}
	db.SetMaxOpenConns(10)
	db.SetMaxIdleConns(5)
	db.SetConnMaxLifetime(5 * time.Minute)

	// Coba sambung sekali untuk memastikan pengaturan benar.
	// Kalau gagal, hanya diberi peringatan; aplikasi tetap jalan.
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()
	if err := db.PingContext(ctx); err != nil {
		log.Printf("PERINGATAN: belum bisa terhubung ke database (%v). Aplikasi tetap jalan, log akan dicoba lagi di request berikutnya.", err)
	} else {
		log.Printf("Terhubung ke database %s di %s", cfg.DBName, where)
	}
	return &mysqlLogStore{db: db}, nil
}

func (s *mysqlLogStore) SaveTTELog(ctx context.Context, e LogEntry) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	_, err := s.db.ExecContext(ctx,
		"INSERT INTO `t_log_tte` (`request`, `response`, `url`, `url_bridging`, `state`) VALUES (?, ?, ?, ?, ?)",
		e.Request, e.Response, e.URL, e.URLBridging, e.State)
	if err != nil {
		log.Printf("GAGAL menyimpan log ke t_log_tte: %v", err)
	}
}

func (s *mysqlLogStore) Close() error { return s.db.Close() }

// ---------------------------------------------------------------------------
// Versi kosong (tidak menyimpan apa-apa) — dipakai kalau DB_ENABLED=false
// ---------------------------------------------------------------------------

type noopLogStore struct{}

func (noopLogStore) SaveTTELog(context.Context, LogEntry) {}
func (noopLogStore) Close() error                         { return nil }
