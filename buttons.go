package main

import (
	"image"
	"image/color"

	"golang.org/x/image/font"
)

// All geometry uses screen pixels. Only the corner and icon edges need
// subpixel coverage, so no supersampled full-screen buffer is required.
func blend(dst, src color.RGBA, a int) color.RGBA {
	mix := func(x, y uint8) uint8 { return uint8((int(x)*(16-a) + int(y)*a + 8) / 16) }
	return color.RGBA{mix(dst.R, src.R), mix(dst.G, src.G), mix(dst.B, src.B), 255}
}
func corners(im *image.RGBA, r image.Rectangle, radius int, outside uint32) {
	for y := 0; y < radius; y++ {
		for x := 0; x < radius; x++ {
			d := 8 * radius
			count := 0
			for i := 1; i < 8; i += 2 {
				for j := 1; j < 8; j += 2 {
					a, b := d-8*x-i, d-8*y-j
					if a*a+b*b > d*d {
						count++
					}
				}
			}
			if count == 0 {
				continue
			}
			for _, u := range []int{r.Min.X + x, r.Max.X - x - 1} {
				for _, v := range []int{r.Min.Y + y, r.Max.Y - y - 1} {
					im.SetRGBA(u, v, blend(im.RGBAAt(u, v), rgb(outside), count))
				}
			}
		}
	}
}
func rounded(im *image.RGBA, r image.Rectangle, radius int, fill, bg uint32) {
	rect(im, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), fill)
	corners(im, r, radius, bg)
}

// Rounded line caps in the same 24-unit grid as the web controls.
func glyph(im *image.RGBA, name string, cx, cy int, col uint32) {
	line := func(x1, y1, x2, y2 int) {
		x1 += cx
		y1 += cy
		x2 += cx
		y2 += cy
		dx, dy := x2-x1, y2-y1
		length := dx*dx + dy*dy
		for y := min(y1, y2) - 1; y <= max(y1, y2)+1; y++ {
			for x := min(x1, x2) - 1; x <= max(x1, x2)+1; x++ {
				count := 0
				for sy := -3; sy <= 3; sy += 2 {
					for sx := -3; sx <= 3; sx += 2 {
						u, v := (x-x1)*8+sx, (y-y1)*8+sy
						dot := u*dx + v*dy
						inside := false
						switch {
						case dot <= 0:
							inside = u*u+v*v <= 64
						case dot >= 8*length:
							u -= 8 * dx
							v -= 8 * dy
							inside = u*u+v*v <= 64
						default:
							cross := u*dy - v*dx
							inside = cross*cross <= 64*length
						}
						if inside {
							count++
						}
					}
				}
				if count > 0 {
					im.SetRGBA(x, y, blend(im.RGBAAt(x, y), rgb(col), count))
				}
			}
		}
	}
	path := func(points ...int) {
		for i := 2; i < len(points); i += 2 {
			line(points[i-2], points[i-1], points[i], points[i+1])
		}
	}
	switch name {
	case "usb":
		path(0, 7, 0, -9)
		path(-3, -6, 0, -10, 3, -6, -3, -6)
		path(0, 5, -6, 1, -6, -3)
		path(0, 2, 6, -2, 6, -5)
		rect(im, cx+4, cy-7, 5, 5, col)
		line(-7, -5, -5, -5)
		line(-7, -4, -5, -4)
		line(-7, -3, -5, -3)
		line(-1, 8, 1, 8)
		line(-1, 9, 1, 9)
		line(-1, 7, 1, 7)
	case "phone":
		path(-4, -9, 4, -9, 6, -7, 6, 7, 4, 9, -4, 9, -6, 7, -6, -7, -4, -9)
		line(-1, 6, 1, 6)
	case "back":
		path(3, -7, -4, 0, 3, 7)
	case "forward":
		path(-3, -7, 4, 0, -3, 7)
	case "close":
		line(-6, -6, 6, 6)
		line(-6, 6, 6, -6)
	case "check":
		path(-7, 0, -2, 5, 7, -5)
	case "bluetooth":
		path(-6, -5, 6, 5, 0, 10, 0, -10, 6, -5, -6, 5)
	case "retry":
		path(-8, -2, -6, -5, -3, -7, 0, -8, 4, -7, 7, -4, 8, 0, 7, 4, 4, 7, 0, 8, -4, 7, -7, 4)
		path(-8, -8, -8, -2, -2, -2)
	case "moon":
		path(-2, -9, -6, -7, -9, -3, -9, 2, -7, 6, -3, 9, 2, 9, 6, 7, 9, 3, 5, 4, 1, 3, -2, 0, -3, -4, -2, -9)
	case "qr":
		for _, a := range [][2]int{{-8, -8}, {2, -8}, {-8, 2}} {
			x, y := a[0], a[1]
			path(x, y, x+6, y, x+6, y+6, x, y+6, x, y)
		}
		path(2, 2, 5, 2, 5, 5, 8, 5, 8, 8)
		line(2, 6, 2, 8)
	case "power":
		path(-5, -7, -8, -4, -9, 1, -7, 6, -4, 8, 0, 9, 4, 8, 7, 6, 9, 1, 8, -4, 5, -7)
		line(0, -10, 0, -1)
	}
}

func (p *painter) button(im *image.RGBA, b button, pressed bool) {
	r := b.box
	x, y := r.Min.X+r.Dx()/2, r.Min.Y+r.Dy()/2
	switch b.style {
	case "tool":
		radius := 18
		if pressed {
			radius = 16
		}
		rounded(im, image.Rect(x-radius, y-radius, x+radius, y+radius), radius, dock, graphite)
		glyph(im, b.icon, x, y, ink)
	case "updates":
		c := uint32(accent)
		if pressed {
			c = ink
		}
		p.text(im, b.label, 185, y+6, -17, 71, c)
	case "back":
		c := uint32(ink)
		if pressed {
			c = accent
		}
		glyph(im, "back", 24, y, c)
		p.text(im, b.label, 44, y+6, -18, 104, c)
	case "choice", "selected":
		bg, fg := uint32(dock), uint32(muted)
		if b.style == "selected" {
			bg = 0x372528
			fg = accent
			rect(im, r.Min.X, r.Min.Y, r.Dx(), r.Dy(), accent)
			r = r.Inset(2)
		}
		if pressed {
			bg = 0x47383d
		}
		rim := uint32(graphite)
		if b.style == "selected" {
			rim = accent
		}
		rounded(im, r, 14-(r.Min.X-b.box.Min.X), bg, rim)
		if b.style == "selected" {
			corners(im, b.box, 14, graphite)
		}
		glyph(im, b.icon, 42, y, fg)
		p.text(im, b.label, 64, y+6, -17, 192, ink)
		if b.style == "selected" {
			glyph(im, "forward", 277, y, accent)
		}
	default:
		bg, fg := uint32(accent), uint32(graphite)
		if b.style == "secondary" {
			bg, fg = dock, ink
		}
		if pressed {
			r = r.Inset(2)
			bg = 0xed9483
			if b.style == "secondary" {
				bg = 0x343847
			}
		}
		rounded(im, r, r.Dy()/2, bg, graphite)
		start := x - font.MeasureString(p.faces[-18], b.label).Ceil()/2
		if b.icon != "" {
			glyph(im, b.icon, start-15, y, fg)
			start += 15
		}
		p.text(im, b.label, start, y+6, -18, 228, fg)
	}
}
