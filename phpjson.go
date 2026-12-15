package main

// =============================================================================
// phpjson.go
// -----------------------------------------------------------------------------
// File ini meniru cara PHP membaca (json_decode) dan menulis (json_encode) JSON.
//
// Kenapa perlu meniru PHP? Karena Go dan PHP menulis JSON dengan sedikit
// berbeda. Contoh:
//   - PHP json_encode("a/b")  -> "a\/b"      (garis miring di-escape)
//   - Go  json.Marshal("a/b") -> "a/b"
//   - PHP json_encode("é")    -> "é"
//   - Go  json.Marshal("é")   -> "é"
//
// Server TTE dan aplikasi pemanggil sudah terbiasa dengan format versi PHP,
// jadi versi Go harus menghasilkan teks yang SAMA PERSIS supaya tidak ada
// yang rusak saat pindah dari PHP ke Go.
// =============================================================================

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"regexp"
	"strconv"
	"strings"
	"unicode/utf8"
)

// -----------------------------------------------------------------------------
// Tipe data "array PHP"
// -----------------------------------------------------------------------------
// Di PHP, array bisa berupa daftar (list) [a, b, c] atau pasangan kunci-nilai
// ["nama" => "Budi"]. Urutan kuncinya juga dijaga. Map bawaan Go TIDAK menjaga
// urutan, jadi kita buat tipe sendiri.

// phpArray = array PHP yang menjaga urutan kunci.
type phpArray struct {
	keys []string
	vals map[string]any
}

func newPHPArray() *phpArray {
	return &phpArray{vals: map[string]any{}}
}

// set mengisi nilai. Kalau kunci sudah ada, nilainya diganti tetapi posisinya
// tetap (sama seperti perilaku PHP).
func (a *phpArray) set(key string, v any) {
	key = normalizePHPKey(key)
	if _, exists := a.vals[key]; !exists {
		a.keys = append(a.keys, key)
	}
	a.vals[key] = v
}

func (a *phpArray) get(key string) (any, bool) {
	v, ok := a.vals[normalizePHPKey(key)]
	return v, ok
}

// nextIndex meniru $arr[] = ... di PHP: indeks berikutnya = angka terbesar + 1.
func (a *phpArray) nextIndex() string {
	next := int64(0)
	for _, k := range a.keys {
		if n, ok := phpIntKey(k); ok && n >= next {
			next = n + 1
		}
	}
	return strconv.FormatInt(next, 10)
}

// isList = true kalau kuncinya 0,1,2,... berurutan. PHP menulis array seperti
// ini sebagai [ ... ], selain itu sebagai { ... }.
func (a *phpArray) isList() bool {
	for i, k := range a.keys {
		if k != strconv.Itoa(i) {
			return false
		}
	}
	return true
}

var phpIntKeyPattern = regexp.MustCompile(`^(0|-?[1-9][0-9]*)$`)

// phpIntKey: PHP mengubah kunci teks "5" menjadi angka 5 (tapi "05" tetap teks).
func phpIntKey(k string) (int64, bool) {
	if !phpIntKeyPattern.MatchString(k) {
		return 0, false
	}
	n, err := strconv.ParseInt(k, 10, 64)
	return n, err == nil
}

func normalizePHPKey(k string) string {
	if n, ok := phpIntKey(k); ok {
		return strconv.FormatInt(n, 10)
	}
	return k
}

// -----------------------------------------------------------------------------
// Angka
// -----------------------------------------------------------------------------
// PHP membedakan angka bulat (int) dan pecahan (float). Kita simpan keduanya.

type phpInt int64
type phpFloat float64

// -----------------------------------------------------------------------------
// MEMBACA JSON seperti json_decode($json, true) di PHP
// -----------------------------------------------------------------------------

// phpJSONDecode membaca teks JSON menjadi nilai ala PHP.
// Hasilnya: nil, bool, phpInt, phpFloat, string, atau *phpArray.
func phpJSONDecode(data []byte) (any, error) {
	dec := json.NewDecoder(bytes.NewReader(data))
	dec.UseNumber() // supaya angka tidak langsung diubah ke float
	v, err := decodeValue(dec)
	if err != nil {
		return nil, err
	}
	// Pastikan tidak ada sisa teks setelah JSON selesai
	if _, err := dec.Token(); err != io.EOF {
		return nil, errors.New("ada teks tambahan setelah JSON")
	}
	return v, nil
}

func decodeValue(dec *json.Decoder) (any, error) {
	tok, err := dec.Token()
	if err != nil {
		return nil, err
	}
	switch t := tok.(type) {
	case json.Delim:
		switch t {
		case '{':
			arr := newPHPArray()
			for dec.More() {
				keyTok, err := dec.Token()
				if err != nil {
					return nil, err
				}
				key, _ := keyTok.(string)
				val, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				arr.set(key, val)
			}
			if _, err := dec.Token(); err != nil { // tutup '}'
				return nil, err
			}
			return arr, nil
		case '[':
			arr := newPHPArray()
			i := 0
			for dec.More() {
				val, err := decodeValue(dec)
				if err != nil {
					return nil, err
				}
				arr.set(strconv.Itoa(i), val)
				i++
			}
			if _, err := dec.Token(); err != nil { // tutup ']'
				return nil, err
			}
			return arr, nil
		}
		return nil, errors.New("JSON tidak valid")
	case json.Number:
		s := t.String()
		// Angka tanpa titik/eksponen dan muat di int64 -> int (sama seperti PHP)
		if !strings.ContainsAny(s, ".eE") {
			if n, err := strconv.ParseInt(s, 10, 64); err == nil {
				return phpInt(n), nil
			}
		}
		f, err := strconv.ParseFloat(s, 64)
		if err != nil {
			return nil, err
		}
		return phpFloat(f), nil
	case string, bool, nil:
		return t, nil
	}
	return nil, errors.New("JSON tidak valid")
}

// -----------------------------------------------------------------------------
// MENULIS JSON seperti json_encode() di PHP
// -----------------------------------------------------------------------------

// Pilihan (flag) yang meniru flag json_encode di PHP.
type phpJSONFlags struct {
	UnescapedSlashes bool // JSON_UNESCAPED_SLASHES: "/" tidak diubah menjadi "\/"
	UnescapedUnicode bool // JSON_UNESCAPED_UNICODE: huruf seperti "é" tidak diubah ke é
}

var errInvalidUTF8 = errors.New("teks bukan UTF-8 yang valid")

// phpJSONEncode menulis nilai ala PHP menjadi teks JSON.
// Sama seperti PHP, kalau ada teks yang bukan UTF-8 valid, hasilnya gagal.
func phpJSONEncode(v any, flags phpJSONFlags) (string, error) {
	var sb strings.Builder
	if err := encodeValue(&sb, v, flags); err != nil {
		return "", err
	}
	return sb.String(), nil
}

func encodeValue(sb *strings.Builder, v any, flags phpJSONFlags) error {
	switch t := v.(type) {
	case nil:
		sb.WriteString("null")
	case bool:
		if t {
			sb.WriteString("true")
		} else {
			sb.WriteString("false")
		}
	case phpInt:
		sb.WriteString(strconv.FormatInt(int64(t), 10))
	case phpFloat:
		sb.WriteString(formatPHPFloat(float64(t)))
	case string:
		return encodeString(sb, t, flags)
	case *phpArray:
		if t.isList() {
			sb.WriteByte('[')
			for i, k := range t.keys {
				if i > 0 {
					sb.WriteByte(',')
				}
				if err := encodeValue(sb, t.vals[k], flags); err != nil {
					return err
				}
			}
			sb.WriteByte(']')
		} else {
			sb.WriteByte('{')
			for i, k := range t.keys {
				if i > 0 {
					sb.WriteByte(',')
				}
				if err := encodeString(sb, k, flags); err != nil {
					return err
				}
				sb.WriteByte(':')
				if err := encodeValue(sb, t.vals[k], flags); err != nil {
					return err
				}
			}
			sb.WriteByte('}')
		}
	default:
		return errors.New("tipe data tidak dikenal")
	}
	return nil
}

const hexDigits = "0123456789abcdef"

// encodeString menulis teks dengan aturan escape milik PHP.
func encodeString(sb *strings.Builder, s string, flags phpJSONFlags) error {
	if !utf8.ValidString(s) {
		return errInvalidUTF8
	}
	sb.WriteByte('"')
	for _, r := range s {
		switch {
		case r == '"':
			sb.WriteString(`\"`)
		case r == '\\':
			sb.WriteString(`\\`)
		case r == '/':
			if flags.UnescapedSlashes {
				sb.WriteByte('/')
			} else {
				sb.WriteString(`\/`)
			}
		case r == '\b':
			sb.WriteString(`\b`)
		case r == '\f':
			sb.WriteString(`\f`)
		case r == '\n':
			sb.WriteString(`\n`)
		case r == '\r':
			sb.WriteString(`\r`)
		case r == '\t':
			sb.WriteString(`\t`)
		case r < 0x20:
			writeUnicodeEscape(sb, r)
		case r < 0x80:
			sb.WriteRune(r)
		default:
			if flags.UnescapedUnicode {
				sb.WriteRune(r)
			} else if r > 0xFFFF {
				// Huruf di luar BMP (mis. emoji) ditulis sebagai pasangan surrogate
				r -= 0x10000
				writeUnicodeEscape(sb, 0xD800+(r>>10))
				writeUnicodeEscape(sb, 0xDC00+(r&0x3FF))
			} else {
				writeUnicodeEscape(sb, r)
			}
		}
	}
	sb.WriteByte('"')
	return nil
}

func writeUnicodeEscape(sb *strings.Builder, r rune) {
	sb.WriteString(`\u`)
	sb.WriteByte(hexDigits[(r>>12)&0xF])
	sb.WriteByte(hexDigits[(r>>8)&0xF])
	sb.WriteByte(hexDigits[(r>>4)&0xF])
	sb.WriteByte(hexDigits[r&0xF])
}

// formatPHPFloat meniru cara PHP 7.1+ menulis angka pecahan di JSON
// (serialize_precision = -1):
//
//	1.5    -> 1.5
//	10.0   -> 10          (tanpa ".0")
//	1e25   -> 1.0e+25
//	0.00001-> 1.0e-5
func formatPHPFloat(f float64) string {
	if f == 0 {
		if 1/f < 0 {
			return "-0"
		}
		return "0"
	}
	// Ambil digit terpendek yang tetap akurat, dalam bentuk eksponen
	e := strconv.FormatFloat(f, 'e', -1, 64) // contoh: "-1.2345e+25"
	mant, expStr, _ := strings.Cut(e, "e")
	exp, _ := strconv.Atoi(expStr)
	decpt := exp + 1 // posisi titik desimal

	if decpt < -3 || decpt > 17 {
		neg := strings.HasPrefix(mant, "-")
		mant = strings.TrimPrefix(mant, "-")
		digits := strings.Replace(mant, ".", "", 1)
		out := digits[:1] + "."
		if len(digits) > 1 {
			out += digits[1:]
		} else {
			out += "0"
		}
		sign := "+"
		if exp < 0 {
			sign = "-"
			exp = -exp
		}
		out += "e" + sign + strconv.Itoa(exp)
		if neg {
			out = "-" + out
		}
		return out
	}
	return strconv.FormatFloat(f, 'f', -1, 64)
}
