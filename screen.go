package main

import (
	"bytes"
	_ "embed"
	"fmt"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"strings"

	xdraw "golang.org/x/image/draw"
	"golang.org/x/image/font"
	"golang.org/x/image/font/opentype"
	"golang.org/x/image/math/fixed"
	"rsc.io/qr"
)

const width, height = 320, 480

type stage byte

const (
	normal stage = iota
	loading
	pickPhone
	dialing
	reconnect
	updating
	updateOffer
	applying
	updated
	chooseOutput
	phoneSetup
	macSetup
	manualOff
	idleReturn
	lowReturn
	stopping
	powerFailed
)

type screen struct {
	title, first, second, third, action       string
	icon, style, url, phone                   string
	names                                     [2]string
	kind                                      stage
	index, total                              int
	command, pressed                          key
	updates, problem, listening, exit, paused bool
	showReturn                                bool
	animation, beat                           int
	battery                                   supply
}

func chooseScreen(phones []pairedDevice, index int) screen {
	s := screen{kind: pickPhone, title: phones[index].name, first: "Tap a device to connect.", total: len(phones), index: index}
	start := index - index%2
	for i := start; i < min(start+2, len(phones)); i++ {
		s.names[i-start] = phones[i].name
	}
	return s
}
func (s screen) forPhone(name string) screen { s.phone = name; return s }
func phoneStandby(d pairedDevice, multiple, updates, lost bool) screen {
	s := connecting.forPhone(d.name)
	s.updates = updates
	if lost {
		s.title = disconnected.title
	}
	if d.playerName != "" {
		s.second = "select " + d.playerName + "."
	}
	if !multiple {
		s.action = ""
		s.command = 0
	}
	return s
}
func codeScreen(addr string) screen {
	return screen{title: "Open SongFrog", first: "Tap your SongFrog icon", second: "or scan this code.", url: addr, action: "Screen off", command: sleepNow, style: "secondary", icon: "moon"}
}
func problem(title, a, b string) screen {
	return screen{title: title, first: a, second: b, problem: true, action: "Try again", command: confirm, icon: "retry"}
}
func (s screen) extraLine(text string) screen { s.third = text; return s }
func linkProblem(title, a, b string) screen {
	s := problem(title, a, b)
	s.kind = reconnect
	return s
}

var (
	reading       = screen{kind: loading, title: "Reading your card…", first: "Looking for music and album art."}
	finding       = screen{kind: loading, title: "Finding devices…", first: "Checking Bluetooth on your HiBy."}
	connecting    = screen{kind: dialing, title: "Waiting to connect", first: "In the other device’s Bluetooth menu,", second: "select your player.", action: "Change device", icon: "bluetooth", style: "secondary", command: backToPhones}
	noBT          = screen{kind: chooseOutput, problem: true, title: "Choose a connection", first: "Bluetooth is unavailable.", second: "You can still use USB.", action: bluetoothLabel, icon: "bluetooth", style: "secondary", command: openPhoneHelp}
	noPhone       = screen{kind: chooseOutput, problem: true, title: "No devices found", first: "Pair a device in CompásOS", second: "or connect via USB.", action: bluetoothLabel, icon: "bluetooth", style: "secondary", command: openPhoneHelp}
	noMusic       = problem("No songs found", "Check your folders or add songs", "to the SongFrog-Music folder.")
	cardError     = problem("Can’t read the card", "Check that your music folders", "open on your HiBy.")
	badFolders    = problem("Check folders.txt", "Use the exact folder names", "from your music card.")
	tooMany       = problem("Too many songs", "Choose folders with up to", "5,000 songs in total.")
	radioError    = linkProblem("Bluetooth unavailable", "Check Bluetooth on both devices.", "")
	panError      = radioError
	bookmarkError = linkProblem("Check the card", "SongFrog can’t read or save", "your private link on the card.")
	disconnected  = linkProblem("Connection lost", "Check Bluetooth on both devices.", "")
	expired       = linkProblem("Session ended", "Try again, then open SongFrog", "on your other device.")
)

//go:embed assets/pond.png
var dayPNG []byte

//go:embed assets/night.png
var nightPNG []byte

//go:embed docs/songfrog.png
var brandPNG []byte

//go:embed assets/InterTight-460.ttf
var bodyTTF []byte

//go:embed assets/InterTight-700.ttf
var headingTTF []byte

type painter struct {
	faces             map[int]font.Face
	day, night, brand image.Image
	cache             *image.RGBA
	static            screen
}

func newPainter() (*painter, error) {
	p := &painter{faces: make(map[int]font.Face)}
	for _, spec := range []struct {
		raw   []byte
		sizes []int
		bold  bool
	}{
		{bodyTTF, []int{14, 16, 17}, false}, {headingTTF, []int{17, 18, 23}, true},
	} {
		f, e := opentype.Parse(spec.raw)
		if e != nil {
			return nil, e
		}
		for _, size := range spec.sizes {
			id := size
			if spec.bold {
				id = -id
			}
			p.faces[id], e = opentype.NewFace(f, &opentype.FaceOptions{Size: float64(size), DPI: 72, Hinting: font.HintingNone})
			if e != nil {
				return nil, e
			}
		}
	}
	for dst, raw := range map[*image.Image][]byte{&p.day: dayPNG, &p.night: nightPNG, &p.brand: brandPNG} {
		img, e := png.Decode(bytes.NewReader(raw))
		if e != nil {
			return nil, e
		}
		if dst == &p.brand {
			*dst = img
			continue
		}
		paper := image.NewRGBA(image.Rect(0, 0, 288, 128))
		crop := img.Bounds()
		crop.Min.Y += 16
		crop.Max.Y -= 12
		xdraw.NearestNeighbor.Scale(paper, paper.Bounds(), img, crop, draw.Src, nil)
		corners(paper, paper.Bounds(), 16, graphite)
		*dst = paper
	}
	return p, nil
}
func rgb(value uint32) color.RGBA {
	return color.RGBA{uint8(value >> 16), uint8(value >> 8), uint8(value), 255}
}

const (
	ink      = 0xfffdf7
	muted    = 0xadb0bd
	accent   = 0xffab98
	graphite = 0x0c0e14
	dock     = 0x222532
	online   = 0xbef887
)

func rect(im *image.RGBA, x, y, w, h int, c uint32) {
	draw.Draw(im, image.Rect(x, y, x+w, y+h), image.NewUniform(rgb(c)), image.Point{}, draw.Src)
}

// A phone's distinguishing number or suffix is often at the end of its name.
func fit(face font.Face, str string, limit int) string {
	str = strings.TrimSpace(str)
	if font.MeasureString(face, str).Ceil() <= limit {
		return str
	}
	runes := []rune(str)
	for n := min(len(runes)-1, 48); n >= 1; n-- {
		line := string(runes[:n-n/3]) + "…" + string(runes[len(runes)-n/3:])
		if font.MeasureString(face, line).Ceil() <= limit {
			return line
		}
	}
	return "…"
}

// Negative point sizes select the heading weight. x=-1 centers the line.
func (p *painter) text(im *image.RGBA, line string, x, y, size, limit int, c uint32) {
	if line == "" {
		return
	}
	face := p.faces[size]
	line = fit(face, line, limit)
	if x < 0 {
		x = (width - font.MeasureString(face, line).Ceil()) / 2
	}
	d := font.Drawer{Dst: im, Src: image.NewUniform(rgb(c)), Face: face, Dot: fixed.P(x, y)}
	d.DrawString(line)
}

func (p *painter) render(s screen) (*image.RGBA, error) {
	// Keep just one raster. Waiting and countdown ticks repaint only
	// the animated area until the text or pressed control changes.
	static := s
	static.beat = 0
	static.animation = 0
	if p.cache != nil && p.static == static {
		animate(p.cache, s)
		return p.cache, nil
	}
	p.cache = nil
	im := image.NewRGBA(image.Rect(0, 0, width, height))
	rect(im, 0, 0, width, height, graphite)
	if s.kind != reconnect && s.kind != updateOffer && s.kind != macSetup && s.kind != phoneSetup {
		xdraw.NearestNeighbor.Scale(im, image.Rect(16, 15, 168, 41), p.brand, p.brand.Bounds(), draw.Over, nil)
	}
	if s.battery.known && !s.updates && (s.kind >= manualOff || s.exit || s.url != "" || s.animation > 0) {
		p.gauge(im, s)
	} else if s.url != "" || s.animation > 0 {
		rounded(im, image.Rect(193, 24, 201, 32), 4, online, graphite)
		p.text(im, "Ready", 208, 33, 14, 54, muted)
	}
	if s.url != "" {
		if err := drawQR(im, s.url); err != nil {
			return nil, err
		}
		p.text(im, s.title, -1, 340, -23, 288, ink)
		p.text(im, s.first, -1, 365, 16, 288, muted)
		p.text(im, s.second, -1, 386, 16, 288, muted)
	} else {
		art := p.day
		if s.problem || s.kind >= manualOff {
			art = p.night
		}
		draw.Draw(im, image.Rect(16, 56, 304, 184), art, image.Point{}, draw.Src)
		switch {
		case s.kind >= manualOff:
			p.text(im, s.title, 16, 224, -23, 288, ink)
			p.text(im, s.first, 16, 256, 17, 288, muted)
			p.text(im, s.second, 16, 279, 17, 288, muted)
			p.text(im, s.third, 16, 311, 16, 288, muted)
		case s.kind == pickPhone:
			heading := "Choose a device"
			if s.total == 1 {
				heading = "Your device"
			}
			if s.total > 2 {
				heading = fmt.Sprintf("Devices · %d / %d", s.index/2+1, (s.total+1)/2)
			}
			p.text(im, heading, 16, 220, -23, 192, ink)
			p.text(im, s.first, 16, 246, 16, 288, muted)
		case s.animation > 0:
			p.text(im, s.title, -1, 242, -23, 288, ink)
			p.text(im, s.first, -1, 275, 17, 288, ink)
			p.text(im, s.second, -1, 300, 16, 288, muted)
		default:
			y := 245
			if s.phone != "" {
				glyph(im, "bluetooth", 25, 220, muted)
				limit := 258
				if s.kind == dialing {
					limit = 196
				}
				p.text(im, s.phone, 44, 226, 16, limit, muted)
				y = 274
			}
			p.text(im, s.title, 16, y, -23, 288, ink)
			p.text(im, s.first, 16, y+32, 17, 288, muted)
			p.text(im, s.second, 16, y+55, 17, 288, muted)
			if s.third != "" {
				p.text(im, s.third, 16, y+78, 17, 288, muted)
			}
			if s.exit {
				glyph(im, "power", 30, 357, accent)
				p.text(im, "Press Power on HiBy to exit", 52, 363, -17, 252, accent)
			}
		}
	}
	for _, b := range s.buttons() {
		p.button(im, b, b.action == s.pressed)
	}
	if s.animation > 0 || s.waiting() {
		p.static = static
		p.cache = im
		animate(im, s)
	}
	return im, nil
}
func (s screen) waiting() bool {
	return s.kind == loading || s.kind == dialing || s.kind == updating || s.kind == applying || s.kind == stopping
}
func animate(im *image.RGBA, s screen) {
	if s.animation > 0 {
		pulse(im, s.animation)
		return
	}
	left, top := 132, 343
	if s.kind == dialing && s.phone != "" {
		left, top = 248, 207
	}
	if s.kind == dialing && s.phone == "" {
		top = 314
	}
	rect(im, left, top, 56, 23, graphite)
	hop := [12]int{0, 2, 6, 9, 6, 2}
	for i := 0; i < 3; i++ {
		x := left + 10 + 14*i
		y := top + 13 - hop[(s.beat+12-i*2)%12]
		rounded(im, image.Rect(x, y, x+8, y+8), 4, accent, graphite)
	}
}
func drawQR(im *image.RGBA, addr string) error {
	code, err := qr.Encode(addr, qr.M)
	if err != nil {
		return err
	}
	step := 252 / (code.Size + 8)
	if step < 3 {
		return fmt.Errorf("link too long for screen")
	}
	off := (width - code.Size*step) / 2
	rounded(im, image.Rect(34, 56, 286, 308), 16, 0xffffff, graphite)
	for j := 0; j < code.Size; j++ {
		for i := 0; i < code.Size; i++ {
			if code.Black(i, j) {
				rect(im, off+i*step, 22+off+j*step, step, step, 0)
			}
		}
	}
	return nil
}
func pulse(im *image.RGBA, n int) {
	rect(im, 55, 340, 210, 40, graphite)
	rect(im, 60, 376, 200, 3, dock)
	rect(im, 60, 376, 200*n/steps, 3, accent)
	wave := [10]int{2, 4, 8, 12, 15, 12, 8, 4, 2, 2}
	for i := 0; i < 7; i++ {
		h := wave[(steps-n+2*i)%10]
		rect(im, 136+7*i, 367-h, 4, h, accent)
	}
}

// Keep the same slot on the right of the header, clear of both the QR
// quiet zone and the exit button.
func (p *painter) gauge(im *image.RGBA, s screen) {
	b := s.battery
	x := 227
	if s.kind >= manualOff || s.exit {
		x = 271
	}
	if s.url != "" || s.animation > 0 {
		rounded(im, image.Rect(x-51, 24, x-43, 32), 4, online, graphite)
	}
	color := uint32(ink)
	if !b.plugged && b.percent <= 10 {
		color = accent
	}
	label := fmt.Sprintf("%d%%", b.percent)
	w := font.MeasureString(p.faces[14], label).Ceil()
	p.text(im, label, x-w-5, 33, 14, 40, color)
	rounded(im, image.Rect(x, 21, x+29, 36), 4, muted, graphite)
	rounded(im, image.Rect(x+1, 22, x+28, 35), 3, graphite, muted)
	rect(im, x+30, 26, 2, 5, muted)
	if b.percent > 0 {
		rect(im, x+3, 24, max(1, 23*b.percent/100), 9, color)
	}
	if b.plugged {
		for y := 0; y < 11; y++ {
			left := x + 15 - y
			if y >= 5 {
				left += 4
			}
			rect(im, left-1, 23+y, 5, 1, graphite)
			rect(im, left, 23+y, 3, 1, online)
		}
	}
}
