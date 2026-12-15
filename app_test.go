package main

// =============================================================================
// app_test.go — PENGUJIAN OTOMATIS
// -----------------------------------------------------------------------------
// Jalankan dengan:   go test ./...
//
// Ada 2 jenis pengujian:
//   A. Perbandingan dengan PHP asli:
//      testdata/php_fixtures.json dibuat oleh PHP (generate_fixtures.php).
//      Hasil Go harus SAMA PERSIS dengan hasil PHP.
//   B. Uji alur lengkap:
//      Menjalankan aplikasi + "server TTE tiruan", lalu mengecek bahwa
//      data diteruskan dengan benar dan jawabannya sesuai.
// =============================================================================

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"
)

type phpFixtures struct {
	PHPVersion string `json:"php_version"`
	JSONCases  []struct {
		Body        string `json:"body"`
		RequestJSON any    `json:"request_json"` // string, atau false kalau gagal
		URL         string `json:"url"`
	} `json:"json_cases"`
	FormCases []struct {
		Body        string `json:"body"`
		RequestJSON string `json:"request_json"`
		AllParams   string `json:"all_params"`
	} `json:"form_cases"`
	ResponseCases []struct {
		Response       *string `json:"response"`
		ResponseBase64 string  `json:"response_base64"`
		EncodedOnce    string  `json:"encoded_once"`
		EncodedTwice   string  `json:"encoded_twice"`
		Reencoded      string  `json:"reencoded"`
	} `json:"response_cases"`
}

func loadFixtures(t *testing.T) phpFixtures {
	t.Helper()
	raw, err := os.ReadFile("testdata/php_fixtures.json")
	if err != nil {
		t.Fatalf("gagal membaca fixtures: %v", err)
	}
	var f phpFixtures
	if err := json.Unmarshal(raw, &f); err != nil {
		t.Fatalf("fixtures rusak: %v", err)
	}
	return f
}

func newJSONRequest(body string) *http.Request {
	r := httptest.NewRequest(http.MethodPost, "/go/ws/tte", strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	return r
}

// A1. Request JSON: "data" harus di-encode sama seperti PHP
func TestSamaDenganPHP_RequestJSON(t *testing.T) {
	f := loadFixtures(t)
	for _, c := range f.JSONCases {
		params := parseRequestParams(newJSONRequest(c.Body), []byte(c.Body))
		data, _ := params.get("data")
		got, err := phpJSONEncode(data, phpJSONFlags{UnescapedSlashes: true})
		if err != nil {
			t.Errorf("body %q: error %v", c.Body, err)
			continue
		}
		if want, _ := c.RequestJSON.(string); got != want {
			t.Errorf("body %q\n  Go : %s\n  PHP: %s", c.Body, got, want)
		}
		if gotURL := paramString(params, "url"); gotURL != c.URL {
			t.Errorf("body %q: url Go=%q PHP=%q", c.Body, gotURL, c.URL)
		}
	}
}

// A2. Request form: nama seperti data[nik] harus diurai sama seperti PHP
func TestSamaDenganPHP_RequestForm(t *testing.T) {
	f := loadFixtures(t)
	for _, c := range f.FormCases {
		r := httptest.NewRequest(http.MethodPost, "/go/ws/tte", strings.NewReader(c.Body))
		r.Header.Set("Content-Type", "application/x-www-form-urlencoded")
		params := parseRequestParams(r, []byte(c.Body))

		all, _ := phpJSONEncode(params, phpJSONFlags{UnescapedSlashes: true})
		if all != c.AllParams {
			t.Errorf("form %q\n  Go : %s\n  PHP: %s", c.Body, all, c.AllParams)
		}
		data, _ := params.get("data")
		got, _ := phpJSONEncode(data, phpJSONFlags{UnescapedSlashes: true})
		if got != c.RequestJSON {
			t.Errorf("form %q data\n  Go : %s\n  PHP: %s", c.Body, got, c.RequestJSON)
		}
	}
}

// A3. Jawaban: encode 1x dan 2x harus sama seperti PHP
func TestSamaDenganPHP_FormatJawaban(t *testing.T) {
	f := loadFixtures(t)
	for _, c := range f.ResponseCases {
		var resp string
		if c.Response != nil {
			resp = *c.Response
		} else {
			b, _ := base64.StdEncoding.DecodeString(c.ResponseBase64)
			resp = string(b)
		}
		if got := encodeResponseLikePHP(resp, 1); got != c.EncodedOnce {
			t.Errorf("1x %q\n  Go : %s\n  PHP: %s", resp, got, c.EncodedOnce)
		}
		if got := encodeResponseLikePHP(resp, 2); got != c.EncodedTwice {
			t.Errorf("2x %q\n  Go : %s\n  PHP: %s", resp, got, c.EncodedTwice)
		}
		// Endpoint signPdfNikPass: json_decode lalu json_encode sekali
		if got := reencodeResponseLikePHP(resp); got != c.Reencoded {
			t.Errorf("reencode %q\n  Go : %s\n  PHP: %s", resp, got, c.Reencoded)
		}
	}
}

// ---------------------------------------------------------------------------
// B. Uji alur lengkap
// ---------------------------------------------------------------------------

// memoryLogStore menyimpan log di memori (pengganti database saat pengujian)
type memoryLogStore struct {
	mu   sync.Mutex
	rows []LogEntry
}

func (m *memoryLogStore) SaveTTELog(_ context.Context, e LogEntry) {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.rows = append(m.rows, e)
}
func (m *memoryLogStore) Close() error { return nil }

func newTestApp(cfg *Config) (*App, *memoryLogStore) {
	if cfg.ForwardTimeout == 0 {
		cfg.ForwardTimeout = 5 * time.Second
	}
	if cfg.MaxBodyBytes == 0 {
		cfg.MaxBodyBytes = 1 << 20
	}
	if cfg.ResponseEncodeTimes == 0 {
		cfg.ResponseEncodeTimes = 2
	}
	store := &memoryLogStore{}
	return &App{cfg: cfg, forwarder: NewForwarder(cfg.ForwardTimeout), logs: store}, store
}

func TestAlurLengkap_Berhasil(t *testing.T) {
	// Server TTE tiruan: mencatat apa yang diterimanya lalu menjawab
	var gotMethod, gotCT, gotBody, gotUser, gotPass, gotPath string
	tte := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotMethod, gotCT, gotPath = r.Method, r.Header.Get("Content-Type"), r.URL.Path
		gotUser, gotPass, _ = r.BasicAuth()
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"status":true,"file":["JVBE/+=="]}`)
	}))
	defer tte.Close()

	app, store := newTestApp(&Config{})
	// URL tanpa "http://" seperti di TteLib.php
	target := strings.TrimPrefix(tte.URL, "http://") + "/api/v2/sign/pdf"
	body := `{"url":"` + target + `","method":"POST","username":"esign","password":"qwerty","data":{"nik":"1","file":["a/b"]}}`

	rec := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, newJSONRequest(body))

	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if ct := rec.Header().Get("Content-Type"); ct != "application/json; charset=utf-8" {
		t.Errorf("Content-Type jawaban = %q", ct)
	}
	if gotMethod != "POST" || gotPath != "/api/v2/sign/pdf" {
		t.Errorf("server TTE menerima %s %s", gotMethod, gotPath)
	}
	if gotCT != "application/json; charset=utf-8" {
		t.Errorf("Content-Type ke TTE = %q", gotCT)
	}
	if gotUser != "esign" || gotPass != "qwerty" {
		t.Errorf("Basic Auth = %q:%q", gotUser, gotPass)
	}
	if gotBody != `{"nik":"1","file":["a/b"]}` {
		t.Errorf("isi ke TTE = %s", gotBody)
	}

	// Jawaban di-encode 2x: decode 2x harus kembali ke jawaban asli TTE
	var once, raw string
	if err := json.Unmarshal(rec.Body.Bytes(), &once); err != nil {
		t.Fatalf("decode ke-1 gagal: %v (%s)", err, rec.Body.String())
	}
	if err := json.Unmarshal([]byte(once), &raw); err != nil {
		t.Fatalf("decode ke-2 gagal: %v", err)
	}
	if raw != `{"status":true,"file":["JVBE/+=="]}` {
		t.Errorf("jawaban asli = %s", raw)
	}

	if len(store.rows) != 1 || store.rows[0].URL != target || store.rows[0].Request != gotBody {
		t.Errorf("log t_log_tte salah: %#v", store.rows)
	}
}

func TestAlurLengkap_ServerTTEMati(t *testing.T) {
	app, store := newTestApp(&Config{})
	body := `{"url":"127.0.0.1:1/api","data":{}}`
	rec := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, newJSONRequest(body))
	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if !strings.Contains(store.rows[0].Response, "Couldn't connect to server") {
		t.Errorf("pesan error = %q", store.rows[0].Response)
	}
}

func TestAlurLengkap_TanpaURL(t *testing.T) {
	app, store := newTestApp(&Config{})
	rec := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, newJSONRequest(`{}`))
	if store.rows[0].Response != curlMsgMalformedURL || store.rows[0].Request != "null" {
		t.Errorf("log = %#v", store.rows)
	}
}

// Di PHP, GET berakhir error 500 berisi "\n" (bug library RestServer). Ditiru.
func TestMetodeSelainPOST_SamaDenganPHP(t *testing.T) {
	app, _ := newTestApp(&Config{ResponseLeadingNewline: true})
	rec := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, httptest.NewRequest(http.MethodGet, "/go/ws/tte", nil))
	if rec.Code != 500 || rec.Body.String() != "\n" || rec.Header().Get("Content-Type") != "text/html; charset=UTF-8" {
		t.Errorf("GET -> %d %q %s", rec.Code, rec.Body.String(), rec.Header().Get("Content-Type"))
	}
}

func TestBarisBaruDiAwalJawaban(t *testing.T) {
	app, _ := newTestApp(&Config{ResponseLeadingNewline: true})
	rec := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, newJSONRequest(`{}`))
	if !strings.HasPrefix(rec.Body.String(), "\n\"") {
		t.Errorf("jawaban tidak diawali baris baru: %q", rec.Body.String())
	}
}

// Versi Go hanya melayani /go/ws/tte. Alamat lama versi PHP (/ws/tte)
// harus 404 di Go, supaya tidak tertukar.
func TestAlamatGo(t *testing.T) {
	app, _ := newTestApp(&Config{TTEURL: "127.0.0.1:1/"})
	cek := map[string]int{
		"/go/ws/tte":                      200,
		"/go/ws/tte/":                     200,
		"/go/ws/tte/sign-pdf-nik-pass":    200,
		"/go/ws/tte/sign-pdf-nik-pass/":   200,
		"/ws/tte":                         404,
		"/index.php/ws/tte":               404,
		"/go/ws/C_Tte/fetch":              404,
		"/go/ws/tte/sign-pdf-nik-pass/xx": 404,
	}
	for p, want := range cek {
		rec := httptest.NewRecorder()
		r := newJSONRequest(`{}`)
		r.URL.Path = p
		app.Routes().ServeHTTP(rec, r)
		if rec.Code != want {
			t.Errorf("%s -> %d, seharusnya %d", p, rec.Code, want)
		}
	}
}

// Endpoint baru: nik/passphrase dipaksa (DEV), kredensial dari config,
// URL = <TTE_URL>api/v2/sign/pdf, jawaban di-encode sekali.
func TestAlurLengkap_SignPdf(t *testing.T) {
	var gotBody, gotUser, gotPass, gotPath string
	tte := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		gotUser, gotPass, _ = r.BasicAuth()
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		w.Header().Set("Content-Type", "application/json")
		io.WriteString(w, `{"status":true,"doc":"a/b"}`)
	}))
	defer tte.Close()

	cfg := &Config{
		TTEState:   "DEV",
		TTEURL:     strings.TrimPrefix(tte.URL, "http://") + "/",
		TTEUser:    "esign",
		TTEPass:    "qwerty",
		TTENikDev:  "1771xxxx",
		TTEPassDev: "rahasiaDEV",
	}
	app, store := newTestApp(cfg)

	// Pemanggil mengirim nik/passphrase sendiri; di DEV harus DITIMPA.
	body := `{"nik":"ABAIKAN","passphrase":"ABAIKAN","file":["a/b"]}`
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, signPdfRoute, strings.NewReader(body))
	r.Header.Set("Content-Type", "application/json")
	app.Routes().ServeHTTP(rec, r)

	if rec.Code != 200 {
		t.Fatalf("status = %d", rec.Code)
	}
	if gotPath != "/api/v2/sign/pdf" {
		t.Errorf("path ke TTE = %q", gotPath)
	}
	if gotUser != "esign" || gotPass != "qwerty" {
		t.Errorf("auth = %q:%q (harus dari config)", gotUser, gotPass)
	}
	// nik & passphrase harus sudah ditimpa nilai DEV; "file" tetap
	if gotBody != `{"nik":"1771xxxx","passphrase":"rahasiaDEV","file":["a/b"]}` {
		t.Errorf("body ke TTE = %s", gotBody)
	}
	// Jawaban di-encode SEKALI: decode sekali harus langsung dapat objek asli
	var raw string
	if err := json.Unmarshal(rec.Body.Bytes(), &raw); err == nil {
		t.Errorf("jawaban seharusnya objek, bukan string ter-encode ganda: %s", rec.Body.String())
	}
	if got := strings.TrimPrefix(rec.Body.String(), "\n"); got != `{"status":true,"doc":"a\/b"}` {
		t.Errorf("jawaban = %s", got)
	}
	// Log: url_bridging & state terisi
	if len(store.rows) != 1 || store.rows[0].State != "DEV" || store.rows[0].URLBridging != "go/ws/tte/sign-pdf-nik-pass" {
		t.Errorf("log salah: %#v", store.rows)
	}
}

// Mode PROD: nik/passphrase TIDAK ditimpa (pakai kiriman pemanggil).
func TestSignPdf_ProdTidakMenimpa(t *testing.T) {
	var gotBody string
	tte := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		gotBody = string(b)
		io.WriteString(w, `{"ok":1}`)
	}))
	defer tte.Close()
	cfg := &Config{TTEState: "PROD", TTEURL: strings.TrimPrefix(tte.URL, "http://") + "/", TTEUser: "u", TTEPass: "p"}
	app, _ := newTestApp(cfg)
	rec := httptest.NewRecorder()
	r := httptest.NewRequest(http.MethodPost, signPdfRoute, strings.NewReader(`{"nik":"PAKAI","passphrase":"PAKAI"}`))
	r.Header.Set("Content-Type", "application/json")
	app.Routes().ServeHTTP(rec, r)
	if gotBody != `{"nik":"PAKAI","passphrase":"PAKAI"}` {
		t.Errorf("PROD body = %s", gotBody)
	}
}

// Pembatasan IP pemanggil + header X-Client-App (padanan checkAllowedIps).
func TestClientCheck(t *testing.T) {
	// Mati (bawaan) -> semua boleh walau tanpa header
	app, _ := newTestApp(&Config{})
	rec := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, newJSONRequest(`{}`))
	if rec.Code != 200 {
		t.Errorf("check mati: %d", rec.Code)
	}

	// Aktif + daftar kosong -> tolak semua (seperti PHP)
	app, _ = newTestApp(&Config{ClientCheckEnabled: true})
	rec = httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, newJSONRequest(`{}`))
	if rec.Code != 403 || strings.TrimPrefix(rec.Body.String(), "\n") != `{"code":403,"error":"Not allowed"}` {
		t.Errorf("daftar kosong -> %d %q", rec.Code, rec.Body.String())
	}

	// Aktif + aturan "IP/siladen"
	app, _ = newTestApp(&Config{ClientCheckEnabled: true, AllowedClients: []string{"203.175.10.90/siladen"}})
	mk := func(ip, appName string) int {
		rec := httptest.NewRecorder()
		r := newJSONRequest(`{}`)
		r.Header.Set("X-Real-IP", ip)
		if appName != "" {
			r.Header.Set("X-Client-App", appName)
		}
		app.Routes().ServeHTTP(rec, r)
		return rec.Code
	}
	if c := mk("203.175.10.90", "siladen"); c != 200 {
		t.Errorf("IP+app benar -> %d", c)
	}
	if c := mk("203.175.10.90", ""); c != 403 {
		t.Errorf("tanpa header app -> %d", c)
	}
	if c := mk("203.175.10.90", "lain"); c != 403 {
		t.Errorf("app salah -> %d", c)
	}
	if c := mk("8.8.8.8", "siladen"); c != 403 {
		t.Errorf("IP lain -> %d", c)
	}
}

// Unit test untuk matchClient/matchIps
func TestMatchClientDanMatchIps(t *testing.T) {
	// Salah tulis "203.175.10.90/siladen": "siladen" = nama app, bukan CIDR.
	// Tanpa header app -> tidak cocok (tidak boleh malah mengizinkan semua).
	if matchClient("203.175.10.90", "", "203.175.10.90/siladen") {
		t.Error("tidak boleh lolos tanpa header app")
	}
	if !matchClient("203.175.10.90", "siladen", "203.175.10.90/siladen") {
		t.Error("harus lolos dengan IP + app benar")
	}
	// CIDR
	if !matchIPs("192.168.1.55", "192.168.1.0/24") {
		t.Error("192.168.1.55 harus masuk /24")
	}
	if matchIPs("192.168.2.1", "192.168.1.0/24") {
		t.Error("192.168.2.1 tidak boleh masuk /24")
	}
	// prefix bukan angka -> ditolak (bukan mengizinkan semua)
	if matchIPs("8.8.8.8", "203.175.10.90/siladen") {
		t.Error("prefix non-angka harus ditolak")
	}
}

func TestPengamanan_APIKey(t *testing.T) {
	app, _ := newTestApp(&Config{APIKey: "kunci-rahasia"})

	rec := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, newJSONRequest(`{}`))
	if rec.Code != 403 {
		t.Errorf("tanpa kunci -> %d, seharusnya 403", rec.Code)
	}

	rec = httptest.NewRecorder()
	r := newJSONRequest(`{}`)
	r.Header.Set("X-API-Key", "kunci-rahasia")
	app.Routes().ServeHTTP(rec, r)
	if rec.Code != 200 {
		t.Errorf("dengan kunci benar -> %d, seharusnya 200", rec.Code)
	}
}

func TestPengamanan_HostTujuan(t *testing.T) {
	app, store := newTestApp(&Config{AllowedTargetHosts: []string{"103.178.15.54"}})

	rec := httptest.NewRecorder()
	app.Routes().ServeHTTP(rec, newJSONRequest(`{"url":"169.254.169.254/latest/meta-data"}`))
	if rec.Code != 403 || len(store.rows) != 0 {
		t.Errorf("host terlarang -> %d (log %d baris)", rec.Code, len(store.rows))
	}
	if !app.checkTargetHost("103.178.15.54/api/v2/sign/pdf") || !app.checkTargetHost("https://103.178.15.54:8443/x") {
		t.Errorf("host yang diizinkan malah ditolak")
	}
}

func TestBacaFileEnv(t *testing.T) {
	dir := t.TempDir()
	path := dir + "/.env"
	os.WriteFile(path, []byte("# komentar\nTEST_X_LISTEN=\"0.0.0.0:9999\"\n\nTEST_X_LIST=A.com, b.com ,\n"), 0o600)
	if err := loadDotEnv(path); err != nil {
		t.Fatal(err)
	}
	defer os.Unsetenv("TEST_X_LISTEN")
	defer os.Unsetenv("TEST_X_LIST")
	if getEnv("TEST_X_LISTEN", "") != "0.0.0.0:9999" {
		t.Errorf("kutip tidak dihapus: %q", getEnv("TEST_X_LISTEN", ""))
	}
	if l := splitList(getEnv("TEST_X_LIST", "")); len(l) != 2 || l[0] != "a.com" {
		t.Errorf("daftar = %#v", l)
	}
}
