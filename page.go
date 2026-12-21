package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"strconv"
	"strings"
)

// Deliver the shell and library together. One interrupted script request
// must not leave a working-looking player with no controls or albums.
// Split the plain response into slices so we never duplicate the catalog.
type libraryPage struct {
	parts      [][]byte
	compressed []byte
	policy     string
	size       int
}

func buildPage(index []byte) *libraryPage {
	read := func(name string) []byte {
		raw, err := frontend.ReadFile("docs/" + name)
		if err != nil {
			panic(err)
		}
		if bytes.ContainsRune(raw, '\r') {
			raw = bytes.ReplaceAll(raw, []byte("\r\n"), []byte("\n"))
		}
		return raw
	}
	head, tail, ok := bytes.Cut(read("index.html"), []byte("</body>"))
	if !ok {
		panic("missing player body")
	}
	head = bytes.Replace(head, []byte(`<link rel="stylesheet" href="style.css">`),
		bytes.Join([][]byte{[]byte("<style>"), read("style.css"), []byte("</style>")}, nil), 1)
	p := &libraryPage{policy: "; script-src"}
	var scripts [][]byte
	for _, name := range []string{"catalog.js", "pond.js", "player.js"} {
		head = bytes.Replace(head, []byte(`<script defer src="`+name+`"></script>`), nil, 1)
		// scanAlbum uses json.Marshal with HTML escaping. Music tags remain
		// data even if they contain an end tag or HTML comment delimiters.
		code := index
		if name != "catalog.js" {
			code = read(name)
		}
		if name == "player.js" && aptxModule != "" {
			decoder := bytes.Replace(read("aptx.js"), []byte("WASM_PAYLOAD"), []byte(aptxModule), 1)
			code = bytes.Join([][]byte{decoder, code}, []byte("\n"))
			p.policy += " 'wasm-unsafe-eval'"
		}
		digest := sha256.Sum256(code)
		p.policy += " 'sha256-" + base64.StdEncoding.EncodeToString(digest[:]) + "'"
		scripts = append(scripts, []byte(`<script data-module="`+name+`">`), code, []byte("</script>\n"))
	}
	p.parts = append([][]byte{head}, scripts...)
	p.parts = append(p.parts, []byte("</body>"), tail)
	var buf bytes.Buffer
	z, _ := gzip.NewWriterLevel(&buf, gzip.BestSpeed)
	for _, part := range p.parts {
		p.size += len(part)
		z.Write(part)
	}
	z.Close()
	p.compressed = buf.Bytes()
	return p
}

func (p *libraryPage) serve(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Vary", "Accept-Encoding")
	header.Set("Content-Security-Policy", header.Get("Content-Security-Policy")+p.policy)
	body, size := p.parts, p.size
	for _, coding := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		if strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			header.Set("Content-Encoding", "gzip")
			body, size = [][]byte{p.compressed}, len(p.compressed)
			break
		}
	}
	header.Set("Content-Length", strconv.Itoa(size))
	if r.Method == "GET" {
		for _, part := range body {
			if _, err := w.Write(part); err != nil {
				return
			}
		}
	}
}
