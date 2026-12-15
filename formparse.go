package main

// =============================================================================
// formparse.go
// -----------------------------------------------------------------------------
// File ini MEMBACA ISI REQUEST yang masuk, dengan hasil yang sama seperti
// $this->post() pada CodeIgniter RestServer di versi PHP.
//
// Versi PHP menerima 2 jenis kiriman:
//   1. JSON   (Content-Type: application/json)
//        {"url":"...","data":{...},"method":"POST","username":"...","password":"..."}
//   2. Form   (Content-Type: application/x-www-form-urlencoded / multipart/form-data)
//        url=...&data[nik]=...&data[passphrase]=...
//
// Untuk form, PHP punya aturan khusus: nama seperti data[nik] otomatis menjadi
// array bersarang. Aturan itu ditiru di sini.
// =============================================================================

import (
	"errors"
	"io"
	"mime"
	"mime/multipart"
	"net/http"
	"net/url"
	"strings"
)

// parseRequestParams membaca isi request dan mengembalikannya sebagai array PHP.
// Kalau isi request tidak bisa dibaca, hasilnya array kosong (sama seperti PHP).
func parseRequestParams(r *http.Request, body []byte) *phpArray {
	mediaType, params, _ := mime.ParseMediaType(r.Header.Get("Content-Type"))

	switch mediaType {
	case "application/json":
		v, err := phpJSONDecode(body)
		if err != nil {
			return newPHPArray() // JSON rusak -> dianggap kosong
		}
		if arr, ok := v.(*phpArray); ok {
			return arr
		}
		return newPHPArray()

	case "application/x-www-form-urlencoded":
		arr := newPHPArray()
		for _, pair := range strings.Split(string(body), "&") {
			if pair == "" {
				continue
			}
			rawKey, rawVal, _ := strings.Cut(pair, "=")
			key, err1 := url.QueryUnescape(rawKey)
			val, err2 := url.QueryUnescape(rawVal)
			if err1 != nil || err2 != nil {
				continue
			}
			setPHPFormValue(arr, key, val)
		}
		return arr

	case "multipart/form-data":
		arr := newPHPArray()
		boundary := params["boundary"]
		if boundary == "" {
			return arr
		}
		mr := multipart.NewReader(strings.NewReader(string(body)), boundary)
		for {
			part, err := mr.NextPart()
			if err != nil {
				break // io.EOF = selesai, error lain = berhenti saja
			}
			// Bagian berupa file (upload) diabaikan, seperti $_POST di PHP
			if part.FileName() != "" || part.FormName() == "" {
				part.Close()
				continue
			}
			data, err := io.ReadAll(part)
			part.Close()
			if err != nil {
				break
			}
			setPHPFormValue(arr, part.FormName(), string(data))
		}
		return arr
	}

	// Jenis isi lain tidak didukung oleh versi PHP -> dianggap kosong
	return newPHPArray()
}

// setPHPFormValue meniru cara PHP mengubah nama field form menjadi array.
// Contoh:
//
//	"url"              -> $p['url']
//	"data[nik]"        -> $p['data']['nik']
//	"data[file][]"     -> $p['data']['file'][] (ditambahkan ke daftar)
func setPHPFormValue(root *phpArray, name, value string) {
	base, rest := name, ""
	if i := strings.IndexByte(name, '['); i > 0 {
		base, rest = name[:i], name[i:]
	}
	// PHP mengganti spasi dan titik pada nama dasar dengan garis bawah
	base = strings.NewReplacer(" ", "_", ".", "_").Replace(base)
	if base == "" {
		return
	}

	subKeys, err := parseBracketKeys(rest)
	if err != nil {
		// Kurung tidak lengkap, mis. "data[nik" -> PHP memakai nama apa adanya
		root.set(strings.NewReplacer(" ", "_", ".", "_", "[", "_").Replace(name), value)
		return
	}

	keys := append([]string{base}, subKeys...)
	cur := root
	for i, k := range keys {
		last := i == len(keys)-1
		if k == "" && i > 0 { // "[]" -> indeks berikutnya
			k = cur.nextIndex()
		}
		if last {
			cur.set(k, value)
			return
		}
		next, ok := cur.get(k)
		child, isArr := next.(*phpArray)
		if !ok || !isArr {
			child = newPHPArray()
			cur.set(k, child)
		}
		cur = child
	}
}

// parseBracketKeys: "[a][b][]" -> ["a","b",""]
func parseBracketKeys(s string) ([]string, error) {
	var keys []string
	for len(s) > 0 {
		if s[0] != '[' {
			break // teks setelah kurung terakhir diabaikan (perilaku PHP)
		}
		end := strings.IndexByte(s, ']')
		if end < 0 {
			return nil, errors.New("kurung tidak ditutup")
		}
		keys = append(keys, s[1:end])
		s = s[end+1:]
	}
	return keys, nil
}
