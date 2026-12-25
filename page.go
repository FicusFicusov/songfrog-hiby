package main

import (
	"bytes"
	"compress/gzip"
	"crypto/sha256"
	"encoding/base64"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
)

// Both variants bundle the scripts and styles. The saved icon caches only
// the generic UI. A fresh, validated JSON response unlocks its controls.
// A temporary address still delivers UI and catalog in one response.
type libraryPage struct {
	parts      [][]byte
	compressed []byte
	policy     string
	size       int
}

var launchPage = sync.OnceValue(func() *libraryPage { return buildPage(nil) })
var uiRevision = digestBytes(appManifest)[:16]

func buildPage(index []byte) *libraryPage {
	read := func(name string) []byte {
		raw, err := frontend.ReadFile("docs/" + name)
		if err != nil {
			panic(err)
		}
		if !strings.HasSuffix(name, ".png") && bytes.ContainsRune(raw, '\r') {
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
	if index == nil {
		for _, file := range []string{"frog.png", "songfrog.png"} {
			data := "data:image/png;base64," + base64.StdEncoding.EncodeToString(read(file))
			head = bytes.ReplaceAll(head, []byte(`src="`+file+`"`), []byte(`src="`+data+`"`))
		}
	}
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
		if index == nil {
			switch name {
			case "catalog.js":
				code = bytes.Replace(read("connect.js"), []byte("SONGFROG_UI_REVISION"), []byte(uiRevision), 1)
			case "player.js":
				code = bytes.Join([][]byte{[]byte("window.SongFrogLink.start(()=>{"), code, []byte("});")}, []byte("\n"))
			}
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

func (a *album) serveCatalog(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Type", "application/json")
	h.Set("X-SongFrog-UI", uiRevision)
	h.Set("X-SongFrog-Player", url.PathEscape(a.playerName))
	h.Set("Vary", "Accept-Encoding")
	if acceptsGzip(r) {
		h.Set("Content-Encoding", "gzip")
		if r.Method == "GET" {
			z, _ := gzip.NewWriterLevel(w, gzip.BestSpeed)
			_, _ = z.Write(a.catalogJSON)
			_ = z.Close()
		}
		return
	}
	h.Set("Content-Length", strconv.Itoa(len(a.catalogJSON)))
	if r.Method == "GET" {
		_, _ = w.Write(a.catalogJSON)
	}
}
func acceptsGzip(r *http.Request) bool {
	for _, coding := range strings.Split(r.Header.Get("Accept-Encoding"), ",") {
		if strings.EqualFold(strings.TrimSpace(coding), "gzip") {
			return true
		}
	}
	return false
}
func (p *libraryPage) serve(w http.ResponseWriter, r *http.Request) {
	header := w.Header()
	header.Set("Content-Type", "text/html; charset=utf-8")
	header.Set("Vary", "Accept-Encoding")
	header.Set("Content-Security-Policy", header.Get("Content-Security-Policy")+p.policy)
	body, size := p.parts, p.size
	if acceptsGzip(r) {
		header.Set("Content-Encoding", "gzip")
		body, size = [][]byte{p.compressed}, len(p.compressed)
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
