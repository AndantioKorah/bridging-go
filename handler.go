package main

// =============================================================================
// handler.go
// -----------------------------------------------------------------------------
// File ini adalah PENGGANTI controller ws/C_Tte.php (fungsi fetch_post).
//
// ALAMAT: versi Go memakai /go/ws/tte (versi PHP: /ws/tte), supaya
// keduanya bisa berjalan berdampingan dan mudah dibedakan.
//
// Alur kerja satu request:
//   1. Pemanggil mengirim POST ke /go/ws/tte berisi:
//        url, data, method, username, password
//   2. (Opsional) cek API key & host tujuan — bawaan: MATI.
//   3. "data" diubah menjadi JSON, lalu diteruskan ke "url" (server TTE).
//   4. Request & jawaban disimpan ke tabel t_log_tte.
//   5. Jawaban server TTE dikirim balik ke pemanggil.
//
// TENTANG FORMAT JAWABAN (penting!)
// Di versi PHP, jawaban server TTE di-json_encode DUA KALI sebelum dikirim:
//   - pertama oleh controller:  $this->response(json_encode($response), 200)
//   - kedua oleh library RestServer yang mengubah data apa pun menjadi JSON.
// Contoh: server TTE menjawab   {"status":true}
//         yang diterima pemanggil: "\"{\\\"status\\\":true}\""
// Versi Go meniru ini persis, supaya aplikasi pemanggil tidak perlu diubah.
// Jumlah encode bisa diatur di .env (RESPONSE_ENCODE_TIMES, bawaan 2).
//
// DUA KEANEHAN VERSI PHP YANG IKUT DITIRU (sudah diuji langsung dengan PHP):
//   a) Setiap jawaban PHP diawali 1 karakter baris baru ("\n"), karena file
//      index.php di repo diawali baris kosong sebelum "<?php". Pembaca JSON
//      mengabaikannya, tetapi tetap ditiru (bisa dimatikan di .env:
//      RESPONSE_LEADING_NEWLINE=false).
//   b) Request selain POST (mis. GET) di PHP berakhir dengan error 500 dan
//      isi kosong, karena ada bug di library RestServer (properti
//      $this->http_status tidak pernah dibuat). Versi Go menjawab sama.
// =============================================================================

import (
	"errors"
	"io"
	"log"
	"net/http"
	"strconv"
	"strings"
	"time"
)

// App menyimpan semua "alat" yang dipakai oleh handler.
type App struct {
	cfg       *Config
	forwarder *Forwarder
	logs      LogStore
}

// Alamat endpoint versi Go. Semua diberi awalan /go/ supaya BERBEDA dengan
// versi PHP (yang memakai /ws/tte dan /ws/tte/sign-pdf-nik-pass), sehingga
// kedua versi bisa berjalan berdampingan tanpa bertabrakan.
//
// Padanan:
//
//	PHP  /ws/tte                   <->  Go  /go/ws/tte
//	PHP  /ws/tte/sign-pdf-nik-pass <->  Go  /go/ws/tte/sign-pdf-nik-pass
const (
	tteRoute     = "/go/ws/tte"
	signPdfRoute = "/go/ws/tte/sign-pdf-nik-pass"
)

// Routes mendaftarkan alamat (URL) yang dilayani aplikasi.
func (a *App) Routes() http.Handler {
	mux := http.NewServeMux()

	// Kedua alamat didaftarkan tepat (tanpa subtree), supaya alamat lain
	// di bawah /go/ws/tte/... otomatis 404 (sama seperti routing PHP).
	// Toleransi garis miring di akhir diurus oleh stripTrailingSlash.
	mux.HandleFunc(tteRoute, a.handleTTE)         // pengganti fetch_post
	mux.HandleFunc(signPdfRoute, a.handleSignPdf) // pengganti signPdfNikPass_post

	// Alamat tambahan untuk mengecek apakah aplikasi hidup.
	mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/plain; charset=utf-8")
		io.WriteString(w, "OK")
	})

	return logRequests(stripTrailingSlash(mux))
}

// stripTrailingSlash menghapus satu garis miring di akhir alamat, supaya
// "/go/ws/tte/" diperlakukan sama dengan "/go/ws/tte".
func stripTrailingSlash(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if len(r.URL.Path) > 1 && strings.HasSuffix(r.URL.Path, "/") {
			r.URL.Path = strings.TrimRight(r.URL.Path, "/")
		}
		next.ServeHTTP(w, r)
	})
}

// handleTTE = pengganti C_Tte::fetch_post()
func (a *App) handleTTE(w http.ResponseWriter, r *http.Request) {
	// --- Pembatasan IP pemanggil (padanan checkAllowedIps di constructor) -
	// Di PHP ini dicek lebih dulu, sebelum apa pun. Kalau mati, selalu lolos.
	if !a.checkClientAllowed(w, r) {
		return
	}

	// Versi PHP hanya punya fetch_post. Selain POST, PHP berakhir dengan
	// error 500 berisi kosong (lihat penjelasan b di atas). Ditiru persis.
	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, a.leadingNewline())
		return
	}

	// --- Pengamanan tambahan (opsional): API key --------------------------
	if !a.checkAPIKey(r) {
		writeJSON(w, http.StatusForbidden, `{"status":false,"error":"Invalid API key "}`)
		return
	}

	// --- Baca isi request (dibatasi ukurannya) ---------------------------
	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, a.cfg.MaxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge,
				`{"status":false,"error":"Ukuran request melebihi batas MAX_BODY_MB"}`)
			return
		}
		writeJSON(w, http.StatusBadRequest, `{"status":false,"error":"Gagal membaca request"}`)
		return
	}
	params := parseRequestParams(r, body)

	// --- Ambil isi parameter, sama seperti $params['...'] di PHP ----------
	targetURL := paramString(params, "url")
	method := paramString(params, "method")
	username := paramString(params, "username")
	password := paramString(params, "password")
	data, _ := params.get("data") // kalau tidak ada -> nil -> "null"

	// json_encode($params['data'], JSON_UNESCAPED_SLASHES)
	requestJSON, err := phpJSONEncode(data, phpJSONFlags{UnescapedSlashes: true})
	if err != nil {
		requestJSON = "" // PHP: json_encode gagal -> false -> dikirim kosong
	}

	// --- Pengamanan 2 (opsional): batasi host tujuan ----------------------
	if !a.checkTargetHost(targetURL) {
		writeJSON(w, http.StatusForbidden, `{"status":false,"error":"Host tujuan tidak diizinkan"}`)
		return
	}

	// --- Teruskan ke server TTE -------------------------------------------
	response := a.forwarder.Forward(ForwardRequest{
		URL:         targetURL,
		Method:      method,
		Username:    username,
		Password:    password,
		RequestJSON: requestJSON,
	})

	// --- Simpan log (sama seperti saveLog di TteLib.php) ------------------
	a.logs.SaveTTELog(r.Context(), LogEntry{
		Request:     requestJSON,
		Response:    response,
		URL:         targetURL,
		URLBridging: uriString(r),
		State:       a.cfg.TTEState,
	})

	// --- Kirim jawaban ke pemanggil ---------------------------------------
	writeJSON(w, http.StatusOK, a.leadingNewline()+encodeResponseLikePHP(response, a.cfg.ResponseEncodeTimes))
}

// handleSignPdf = pengganti C_Tte::signPdfNikPass_post()
//
// Beda dengan handleTTE:
//   - alamat & kredensial server TTE diambil dari pengaturan (.env), BUKAN
//     dari pemanggil;
//   - URL tujuan selalu <TTE_URL>api/v2/sign/pdf;
//   - dalam mode DEV, "nik" dan "passphrase" DIPAKSA memakai nilai dari .env
//     (menimpa kiriman pemanggil), persis seperti versi PHP;
//   - seluruh isi body yang dikirim pemanggil menjadi "data" yang diteruskan;
//   - jawaban server TTE di-json_decode lalu di-json_encode SEKALI
//     (bukan dua kali seperti handleTTE). Kalau jawaban bukan JSON yang sah,
//     hasilnya menjadi "null" — sama seperti versi PHP.
func (a *App) handleSignPdf(w http.ResponseWriter, r *http.Request) {
	if !a.checkClientAllowed(w, r) {
		return
	}

	if r.Method != http.MethodPost {
		w.Header().Set("Content-Type", "text/html; charset=UTF-8")
		w.WriteHeader(http.StatusInternalServerError)
		io.WriteString(w, a.leadingNewline())
		return
	}

	body, err := io.ReadAll(http.MaxBytesReader(w, r.Body, a.cfg.MaxBodyBytes))
	if err != nil {
		var tooLarge *http.MaxBytesError
		if errors.As(err, &tooLarge) {
			writeJSON(w, http.StatusRequestEntityTooLarge,
				`{"status":false,"error":"Ukuran request melebihi batas MAX_BODY_MB"}`)
			return
		}
		writeJSON(w, http.StatusBadRequest, `{"status":false,"error":"Gagal membaca request"}`)
		return
	}

	// Seluruh body menjadi "data" yang akan ditandatangani.
	data := parseRequestParams(r, body)

	// Mode DEV: paksa nik & passphrase dari pengaturan (menimpa kiriman pemanggil).
	if a.cfg.TTEState == "DEV" {
		data.set("nik", a.cfg.TTENikDev)
		data.set("passphrase", a.cfg.TTEPassDev)
	}

	requestJSON, err := phpJSONEncode(data, phpJSONFlags{UnescapedSlashes: true})
	if err != nil {
		requestJSON = ""
	}

	targetURL := a.cfg.TTEURL + "api/v2/sign/pdf"

	response := a.forwarder.Forward(ForwardRequest{
		URL:         targetURL,
		Method:      http.MethodPost,
		Username:    a.cfg.TTEUser,
		Password:    a.cfg.TTEPass,
		RequestJSON: requestJSON,
	})

	a.logs.SaveTTELog(r.Context(), LogEntry{
		Request:     requestJSON,
		Response:    response,
		URL:         targetURL,
		URLBridging: uriString(r),
		State:       a.cfg.TTEState,
	})

	// json_decode lalu json_encode SEKALI (JSON_UNESCAPED_UNICODE), seperti
	// $this->response(json_decode($response), 200) di versi PHP.
	writeJSON(w, http.StatusOK, a.leadingNewline()+reencodeResponseLikePHP(response))
}

// reencodeResponseLikePHP meniru $this->response(json_decode($response), 200):
// jawaban server TTE di-decode lalu di-encode sekali (unescaped unicode).
// Kalau bukan JSON yang sah, hasilnya "null" (perilaku json_decode PHP).
func reencodeResponseLikePHP(response string) string {
	v, err := phpJSONDecode([]byte(response))
	if err != nil {
		return "null"
	}
	out, err := phpJSONEncode(v, phpJSONFlags{UnescapedUnicode: true})
	if err != nil {
		return "null"
	}
	return out
}

// uriString meniru uri_string() di CodeIgniter: alamat tanpa garis miring awal.
func uriString(r *http.Request) string {
	return strings.TrimPrefix(r.URL.Path, "/")
}

// leadingNewline: "\n" di awal jawaban, meniru index.php versi PHP.
func (a *App) leadingNewline() string {
	if a.cfg.ResponseLeadingNewline {
		return "\n"
	}
	return ""
}

// encodeResponseLikePHP meng-encode teks jawaban sebanyak `times` kali.
//   - encode ke-1: json_encode($response)                     (flag bawaan PHP)
//   - encode ke-2: json_encode(..., JSON_UNESCAPED_UNICODE)   (oleh RestServer)
//
// Kalau times = 0, jawaban server TTE dikirim mentah-mentah.
func encodeResponseLikePHP(response string, times int) string {
	if times == 0 {
		return response
	}
	var value any = response
	out := ""
	for i := 0; i < times; i++ {
		flags := phpJSONFlags{}
		if i > 0 {
			flags.UnescapedUnicode = true
		}
		encoded, err := phpJSONEncode(value, flags)
		if err != nil {
			// PHP: json_encode gagal (mis. teks bukan UTF-8) menghasilkan false
			value = false
			out = "false"
			continue
		}
		value = encoded
		out = encoded
	}
	return out
}

// paramString mengambil parameter sebagai teks, meniru cara PHP mengubah
// nilai menjadi string saat dipakai oleh curl.
func paramString(params *phpArray, key string) string {
	v, ok := params.get(key)
	if !ok {
		return ""
	}
	switch t := v.(type) {
	case string:
		return t
	case phpInt:
		return strconv.FormatInt(int64(t), 10)
	case phpFloat:
		return strconv.FormatFloat(float64(t), 'G', 14, 64)
	case bool:
		if t {
			return "1"
		}
		return ""
	case *phpArray:
		return "Array"
	}
	return ""
}

func writeJSON(w http.ResponseWriter, status int, body string) {
	w.Header().Set("Content-Type", "application/json; charset=utf-8")
	w.WriteHeader(status)
	io.WriteString(w, body)
}

// ---------------------------------------------------------------------------
// Pencatat setiap request yang masuk (ditulis ke log aplikasi).
// Isi data/password TIDAK ikut dicatat, hanya ringkasannya.
// ---------------------------------------------------------------------------

type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (s *statusRecorder) WriteHeader(code int) {
	s.status = code
	s.ResponseWriter.WriteHeader(code)
}

func logRequests(next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Printf("%s %s -> %d (%s) dari %s", r.Method, r.URL.Path, rec.status,
			time.Since(start).Round(time.Millisecond), clientIP(r))
	})
}

// clientIP mengambil IP asli pemanggil (Nginx mengirimnya lewat header X-Real-IP).
func clientIP(r *http.Request) string {
	if ip := r.Header.Get("X-Real-IP"); ip != "" {
		return ip
	}
	return r.RemoteAddr
}
