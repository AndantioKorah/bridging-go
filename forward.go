package main

// =============================================================================
// forward.go
// -----------------------------------------------------------------------------
// File ini adalah PENGGANTI fungsi postCurl() di TteLib.php.
//
// Tugasnya: meneruskan (forward) data ke server TTE, lalu mengembalikan
// jawaban server TTE apa adanya.
//
// Perilaku yang ditiru dari versi PHP:
//   - data dikirim sebagai JSON (json_encode dengan JSON_UNESCAPED_SLASHES)
//   - header  Content-Type: application/json; charset=utf-8
//   - login   Basic Auth (username:password)
//   - batas waktu 50 detik
//   - sertifikat SSL TIDAK dicek (sama dengan CURLOPT_SSL_VERIFYPEER = false)
//   - redirect TIDAK diikuti (PHP tidak memasang CURLOPT_FOLLOWLOCATION)
//   - kalau URL tidak diawali http:// atau https://, dianggap http://
//     (seperti curl, contoh "103.178.15.54/api/v2/sign/pdf")
//   - kalau gagal terhubung, yang dikembalikan adalah PESAN ERROR berupa teks
// =============================================================================

import (
	"bytes"
	"crypto/tls"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"strings"
	"time"
)

// ForwardRequest berisi data yang akan diteruskan ke server TTE.
type ForwardRequest struct {
	URL         string // alamat server TTE tujuan
	Method      string // biasanya "POST"
	Username    string // username Basic Auth
	Password    string // password Basic Auth
	RequestJSON string // isi "data" yang sudah diubah menjadi JSON
}

// Forwarder adalah "pengirim" yang dipakai berulang kali untuk semua request.
type Forwarder struct {
	client  *http.Client
	timeout time.Duration
}

// NewForwarder menyiapkan pengirim dengan batas waktu tertentu.
func NewForwarder(timeout time.Duration) *Forwarder {
	transport := &http.Transport{
		Proxy: http.ProxyFromEnvironment,
		// Sama dengan PHP: sertifikat SSL server tujuan tidak diperiksa.
		TLSClientConfig:     &tls.Config{InsecureSkipVerify: true}, //nolint:gosec
		MaxIdleConnsPerHost: 10,
	}
	return &Forwarder{
		timeout: timeout,
		client: &http.Client{
			Transport: transport,
			Timeout:   timeout,
			// Jangan ikuti redirect; kembalikan jawaban pertama apa adanya.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}
}

// normalizeTargetURL meniru curl: alamat tanpa "http://" dianggap http://.
func normalizeTargetURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if !strings.Contains(raw, "://") {
		return "http://" + raw
	}
	return raw
}

// Forward mengirim request ke server TTE.
// Hasilnya SELALU berupa teks:
//   - kalau berhasil: isi jawaban server TTE (apa pun status HTTP-nya)
//   - kalau gagal   : pesan error (mirip pesan error curl di PHP)
func (f *Forwarder) Forward(req ForwardRequest) string {
	if strings.TrimSpace(req.URL) == "" {
		return curlMsgMalformedURL
	}
	target := normalizeTargetURL(req.URL)

	method := strings.TrimSpace(req.Method)
	if method == "" {
		method = http.MethodPost // curl memakai POST kalau ada isi yang dikirim
	}

	httpReq, err := http.NewRequest(method, target, bytes.NewBufferString(req.RequestJSON))
	if err != nil {
		return curlMsgMalformedURL
	}
	httpReq.Header.Set("Content-Type", "application/json; charset=utf-8")
	httpReq.Header.Set("Accept", "*/*")
	// CURLOPT_USERPWD di PHP selalu dipasang, walaupun username/password kosong
	httpReq.SetBasicAuth(req.Username, req.Password)

	start := time.Now()
	resp, err := f.client.Do(httpReq)
	if err != nil {
		return curlLikeError(err, httpReq.URL, time.Since(start))
	}
	defer resp.Body.Close()

	body, err := io.ReadAll(resp.Body)
	if err != nil {
		return curlLikeError(err, httpReq.URL, time.Since(start))
	}
	return string(body)
}

// Pesan curl di PHP 8 kalau URL kosong / tidak valid.
const curlMsgMalformedURL = "URL rejected: Malformed input to a URL function"

// curlLikeError membuat pesan error yang mirip dengan pesan curl di PHP,
// supaya isi log di database tetap mudah dibandingkan dengan log lama.
func curlLikeError(err error, u *url.URL, elapsed time.Duration) string {
	host := u.Hostname()
	port := u.Port()
	if port == "" {
		if u.Scheme == "https" {
			port = "443"
		} else {
			port = "80"
		}
	}
	ms := elapsed.Milliseconds()

	var dnsErr *net.DNSError
	var netErr net.Error
	switch {
	case errors.As(err, &dnsErr):
		return "Could not resolve host: " + host
	case errors.As(err, &netErr) && netErr.Timeout():
		return fmt.Sprintf("Operation timed out after %d milliseconds with 0 bytes received", ms)
	case errors.Is(err, os.ErrDeadlineExceeded):
		return fmt.Sprintf("Operation timed out after %d milliseconds with 0 bytes received", ms)
	case strings.Contains(err.Error(), "connection refused"):
		return fmt.Sprintf("Failed to connect to %s port %s after %d ms: Couldn't connect to server", host, port, ms)
	case strings.Contains(err.Error(), "unsupported protocol scheme"):
		return fmt.Sprintf("Protocol \"%s\" not supported", u.Scheme)
	}
	return err.Error()
}
