<?php
// =============================================================================
// generate_fixtures.php
// -----------------------------------------------------------------------------
// Script ini dijalankan dengan PHP ASLI untuk menghasilkan "kunci jawaban"
// (php_fixtures.json). Pengujian Go (go test) lalu membandingkan hasil Go
// dengan kunci jawaban ini, supaya kita YAKIN versi Go = versi PHP.
//
// Cara menjalankan (hanya perlu kalau ingin membuat ulang kunci jawaban):
//   php testdata/generate_fixtures.php > testdata/php_fixtures.json
// =============================================================================

// Meniru Format::to_array() milik RestServer
function to_array($data) {
    if (!is_array($data)) $data = (array) $data;
    $out = [];
    foreach ((array) $data as $k => $v) {
        $out[$k] = (is_object($v) || is_array($v)) ? to_array($v) : $v;
    }
    return $out;
}

// 1) Request JSON -> json_encode($params['data'], JSON_UNESCAPED_SLASHES)
$jsonBodies = [
    '{"url":"103.178.15.54/api/v2/sign/pdf","method":"POST","username":"esign","password":"qwerty","data":{"nik":"7171","passphrase":"a/b\\\\c\"d","file":["JVBERi0xLjQK/+=="],"signatureProperties":[{"tampilan":"VISIBLE","page":1,"originX":12.5,"originY":0.0,"width":100.0,"location":"Manado","reason":"Persetujuan Cuti é ü 😀"}]}}',
    '{"data":{}}',
    '{"data":[]}',
    '{"data":{"0":"a","1":"b"}}',
    '{"data":{"1":"a","0":"b"}}',
    '{"data":{"05":"x","5":"y","-3":"z"}}',
    '{"data":{"a":1,"a":2,"b":3}}',
    '{"data":[1.0,1.5,-0.0,1e25,0.0001,0.00001,123456789012345678,9223372036854775808,1e15,1e17,1.25e-7,3.14159265358979]}',
    '{"data":[true,false,null,"<script>&amp;\u0001\t\n"]}',
    '{"data":"plain string with / slash"}',
    '{"url":"x"}',
    '   {"data":{"k":"v"}}   ',
    'ini bukan json',
    '"string saja"',
];
$jsonCases = [];
foreach ($jsonBodies as $b) {
    $params = to_array(json_decode(trim($b)));
    $data = isset($params['data']) ? $params['data'] : null;
    $jsonCases[] = [
        'body' => $b,
        'request_json' => json_encode($data, JSON_UNESCAPED_SLASHES),
        'url' => isset($params['url']) ? (string)$params['url'] : '',
    ];
}

// 2) Request form -> parse_str (pengurai yang sama dengan $_POST)
$formBodies = [
    'url=103.178.15.54%2Fapi%2Fv2%2Fsign%2Fpdf&method=POST&username=esign&password=qwerty&data%5Bnik%5D=7171&data%5Bpassphrase%5D=rahasia',
    'data[file][]=a&data[file][]=b&data[file][5]=c&data[file][]=d',
    'data[a][b][c]=deep&data[a][x]=y',
    'my.field=1&my field=2&data[x.y]=3',
    'data[0]=p&data[1]=q',
    'data=scalar&data[k]=v',
    'data[k]=v&data=scalar',
    'data[unclosed=1',
    'data[a]b=1',
];
$formCases = [];
foreach ($formBodies as $b) {
    parse_str($b, $params);
    $data = isset($params['data']) ? $params['data'] : null;
    $formCases[] = [
        'body' => $b,
        'request_json' => json_encode($data, JSON_UNESCAPED_SLASHES),
        'all_params' => json_encode($params, JSON_UNESCAPED_SLASHES),
    ];
}

// 3) Jawaban -> json_encode(json_encode($response), JSON_UNESCAPED_UNICODE)
$responses = [
    '{"status":true,"file":["JVBERi0x/+=="],"message":"Berhasil é"}',
    '{"error":"Unauthorized","status_code":401}',
    'Failed to connect to 103.178.15.54 port 80 after 3 ms: Connection refused',
    "teks\tdengan\nbaris\r\nbaru dan \"kutip\" \\ / 😀",
    '',
];
$respCases = [];
foreach ($responses as $r) {
    $once = json_encode($r);
    $respCases[] = [
        'response' => $r,
        'encoded_once' => $once,
        'encoded_twice' => json_encode($once, JSON_UNESCAPED_UNICODE),
        // signPdfNikPass: $this->response(json_decode($response), 200) -> encode sekali
        'reencoded' => json_encode(json_decode($r), JSON_UNESCAPED_UNICODE),
    ];
}
// Teks yang bukan UTF-8 valid: json_encode gagal -> false
$bad = "\xff\xfe";
$respCases[] = [
    'response_base64' => base64_encode($bad),
    'encoded_once' => json_encode(json_encode($bad)),   // json_encode(false)
    'encoded_twice' => json_encode(json_encode($bad), JSON_UNESCAPED_UNICODE),
    'reencoded' => json_encode(json_decode($bad), JSON_UNESCAPED_UNICODE),
];

echo json_encode([
    'php_version' => PHP_VERSION,
    'json_cases' => $jsonCases,
    'form_cases' => $formCases,
    'response_cases' => $respCases,
], JSON_PRETTY_PRINT | JSON_UNESCAPED_SLASHES | JSON_UNESCAPED_UNICODE);
