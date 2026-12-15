package main

// =============================================================================
// security.go
// -----------------------------------------------------------------------------
// Berisi semua pengecekan keamanan sebelum request diproses.
//
// 1. PEMBATASAN IP PEMANGGIL (padanan checkAllowedIps di versi PHP)
//    Dikendalikan oleh CLIENT_CHECK_ENABLED di .env.
//    - CLIENT_CHECK_ENABLED=false (bawaan): semua IP boleh (tidak dicek).
//    - CLIENT_CHECK_ENABLED=true : hanya IP di ALLOWED_CLIENTS yang boleh.
//      Kalau daftar kosong, SEMUA request ditolak (sama seperti versi PHP).
//    Format aturan ALLOWED_CLIENTS (dipisah koma):
//      "203.175.10.90"           -> IP tunggal
//      "192.168.1.0/24"          -> satu jaringan (CIDR)
//      "203.175.10.90/siladen"   -> IP + wajib header "X-Client-App: siladen"
//
// 2. API KEY (opsional, bawaan MATI) — hanya pada endpoint /go/ws/tte.
//    Kalau API_KEY diisi, request wajib membawa header X-API-Key.
//
// 3. BATASAN HOST TUJUAN (opsional, bawaan MATI) — hanya pada /go/ws/tte.
//    Kalau ALLOWED_TARGET_HOSTS diisi, "url" hanya boleh ke host tersebut.
//
// Cara menyalakan semuanya dijelaskan di README.md.
// =============================================================================

import (
	"crypto/subtle"
	"net"
	"net/http"
	"net/url"
	"strconv"
	"strings"
)

// checkClientAllowed = padanan checkAllowedIps() di versi PHP.
// Mengembalikan true kalau request boleh lanjut. Kalau ditolak, fungsi ini
// SUDAH menulis jawaban 403 ke w, dan pemanggil cukup "return".
func (a *App) checkClientAllowed(w http.ResponseWriter, r *http.Request) bool {
	// Pengamanan mati -> semua boleh.
	if !a.cfg.ClientCheckEnabled {
		return true
	}

	// Daftar kosong -> tolak semua (sama seperti versi PHP).
	if len(a.cfg.AllowedClients) == 0 {
		a.writeForbiddenClient(w)
		return false
	}

	ip := realClientIP(r)
	app := strings.ToLower(strings.TrimSpace(r.Header.Get("X-Client-App")))

	for _, rule := range a.cfg.AllowedClients {
		if matchClient(ip, app, strings.TrimSpace(rule)) {
			return true
		}
	}

	a.writeForbiddenClient(w)
	return false
}

// writeForbiddenClient menulis jawaban 403 yang sama persis dengan versi PHP:
//
//	$this->response(['code' => 403, 'error' => 'Not allowed'], 403)
func (a *App) writeForbiddenClient(w http.ResponseWriter) {
	writeJSON(w, http.StatusForbidden, a.leadingNewline()+`{"code":403,"error":"Not allowed"}`)
}

// matchClient = padanan fungsi matchClient() di General_helper.php.
// Aturan "203.175.10.90/siladen": IP harus cocok DAN header X-Client-App = "siladen".
func matchClient(ip, app, rule string) bool {
	if rule == "" {
		return false
	}

	parts := strings.Split(rule, "/")

	// Bagian terakhir berupa teks (bukan angka) = nama aplikasi yang diwajibkan.
	appWajib := ""
	if len(parts) > 1 {
		last := parts[len(parts)-1]
		if !isAllDigit(last) {
			appWajib = strings.ToLower(last)
			parts = parts[:len(parts)-1]
		}
	}

	if appWajib != "" && app != appWajib {
		return false
	}

	return matchIPs(ip, strings.Join(parts, "/"))
}

// matchIPs = padanan fungsi matchIps() di General_helper.php.
// Menerima IP tunggal ("203.175.10.90") atau jaringan CIDR ("192.168.1.0/24").
func matchIPs(ip, rule string) bool {
	if rule == "" {
		return false
	}

	// IP tunggal
	if !strings.Contains(rule, "/") {
		return ip == rule
	}

	// Jaringan (CIDR): prefix wajib angka 1–32
	bits := strings.SplitN(rule, "/", 2)
	jaringan, prefixStr := bits[0], bits[1]
	if !isAllDigit(prefixStr) {
		return false
	}
	prefix, _ := strconv.Atoi(prefixStr)
	if prefix < 1 || prefix > 32 {
		return false
	}

	ipLong, ok1 := ipv4ToUint32(ip)
	netLong, ok2 := ipv4ToUint32(jaringan)
	if !ok1 || !ok2 {
		return false
	}

	mask := uint32(0xFFFFFFFF) << (32 - uint(prefix))
	return (ipLong & mask) == (netLong & mask)
}

// ipv4ToUint32 mengubah "192.168.1.10" menjadi angka (padanan ip2long di PHP).
func ipv4ToUint32(s string) (uint32, bool) {
	ip := net.ParseIP(strings.TrimSpace(s))
	if ip == nil {
		return 0, false
	}
	ip4 := ip.To4()
	if ip4 == nil {
		return 0, false // bukan IPv4
	}
	return uint32(ip4[0])<<24 | uint32(ip4[1])<<16 | uint32(ip4[2])<<8 | uint32(ip4[3]), true
}

func isAllDigit(s string) bool {
	if s == "" {
		return false
	}
	for _, c := range s {
		if c < '0' || c > '9' {
			return false
		}
	}
	return true
}

// realClientIP mengambil IP asli pemanggil, tanpa nomor port.
// Nginx mengirim IP asli lewat header X-Real-IP.
func realClientIP(r *http.Request) string {
	if ip := strings.TrimSpace(r.Header.Get("X-Real-IP")); ip != "" {
		return ip
	}
	if host, _, err := net.SplitHostPort(r.RemoteAddr); err == nil {
		return host
	}
	return r.RemoteAddr
}

// ---------------------------------------------------------------------------
// Pengamanan opsional tambahan (bukan bagian versi PHP): API key & host tujuan.
// ---------------------------------------------------------------------------

// checkAPIKey mengembalikan true kalau request boleh lanjut.
func (a *App) checkAPIKey(r *http.Request) bool {
	if a.cfg.APIKey == "" {
		return true // pengamanan mati
	}
	given := r.Header.Get("X-API-Key")
	return subtle.ConstantTimeCompare([]byte(given), []byte(a.cfg.APIKey)) == 1
}

// checkTargetHost mengembalikan true kalau host tujuan diizinkan.
func (a *App) checkTargetHost(rawURL string) bool {
	if len(a.cfg.AllowedTargetHosts) == 0 {
		return true // pengamanan mati
	}
	u, err := url.Parse(normalizeTargetURL(rawURL))
	if err != nil {
		return false
	}
	host := strings.ToLower(u.Hostname())
	hostPort := strings.ToLower(u.Host)
	for _, allowed := range a.cfg.AllowedTargetHosts {
		if allowed == host || allowed == hostPort {
			return true
		}
	}
	return false
}
