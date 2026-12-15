package main

// =============================================================================
// main.go — TITIK AWAL aplikasi bridging versi Go
// -----------------------------------------------------------------------------
// Urutan saat aplikasi dijalankan:
//   1. Baca pengaturan dari file .env
//   2. Sambungkan ke database (untuk log t_log_tte)
//   3. Nyalakan web server di alamat APP_LISTEN (bawaan 127.0.0.1:8080)
//   4. Tunggu sampai diminta berhenti (Ctrl+C atau "systemctl stop"),
//      lalu selesaikan request yang sedang berjalan sebelum benar-benar mati.
//
// Cara menjalankan:
//   ./bridging-go                  -> membaca .env di folder yang sama
//   ./bridging-go -env /path/.env  -> membaca .env dari lokasi lain
// =============================================================================

import (
	"context"
	"errors"
	"flag"
	"log"
	"net/http"
	"os"
	"os/signal"
	"path/filepath"
	"syscall"
	"time"
)

// Versi aplikasi (diisi otomatis saat build, lihat build.sh)
var version = "dev"

func main() {
	envPath := flag.String("env", defaultEnvPath(), "lokasi file .env")
	showVersion := flag.Bool("version", false, "tampilkan versi lalu keluar")
	flag.Parse()

	if *showVersion {
		println("bridging-go versi", version)
		return
	}

	// 1. Baca pengaturan
	cfg, err := LoadConfig(*envPath)
	if err != nil {
		log.Fatalf("Gagal membaca pengaturan: %v", err)
	}

	// 2. Siapkan penyimpanan log
	var logs LogStore = noopLogStore{}
	if cfg.DBEnabled {
		logs, err = NewMySQLLogStore(cfg)
		if err != nil {
			log.Fatalf("Pengaturan database salah: %v", err)
		}
	} else {
		log.Printf("DB_ENABLED=false: log tidak disimpan ke database")
	}
	defer logs.Close()

	app := &App{
		cfg:       cfg,
		forwarder: NewForwarder(cfg.ForwardTimeout),
		logs:      logs,
	}

	// 3. Nyalakan web server
	server := &http.Server{
		Addr:              cfg.ListenAddr,
		Handler:           app.Routes(),
		ReadHeaderTimeout: 10 * time.Second,
		// Batas waktu menulis jawaban harus lebih lama dari batas waktu
		// menunggu server TTE (50 detik), supaya jawaban tidak terpotong.
		WriteTimeout: cfg.ForwardTimeout + 30*time.Second,
		IdleTimeout:  120 * time.Second,
	}

	log.Printf("bridging-go %s berjalan di http://%s", version, cfg.ListenAddr)
	log.Printf("Pengamanan API key: %s | Pembatasan host tujuan: %s",
		onOff(cfg.APIKey != ""), onOff(len(cfg.AllowedTargetHosts) > 0))

	go func() {
		if err := server.ListenAndServe(); err != nil && !errors.Is(err, http.ErrServerClosed) {
			log.Fatalf("Web server berhenti karena error: %v", err)
		}
	}()

	// 4. Tunggu sinyal berhenti
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, syscall.SIGINT, syscall.SIGTERM)
	<-stop
	log.Printf("Menerima perintah berhenti, menyelesaikan request yang tersisa...")

	ctx, cancel := context.WithTimeout(context.Background(), cfg.ForwardTimeout+10*time.Second)
	defer cancel()
	if err := server.Shutdown(ctx); err != nil {
		log.Printf("Berhenti paksa: %v", err)
	}
	log.Printf("Aplikasi berhenti.")
}

// defaultEnvPath: file .env dicari di folder yang sama dengan file aplikasi.
func defaultEnvPath() string {
	exe, err := os.Executable()
	if err != nil {
		return ".env"
	}
	return filepath.Join(filepath.Dir(exe), ".env")
}

func onOff(b bool) string {
	if b {
		return "AKTIF"
	}
	return "mati"
}
