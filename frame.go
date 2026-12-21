package main

import (
	"encoding/binary"
	"errors"
	"image"
)

type frameLayout struct {
	x, y, stride, bpp, capacity int
	format                      [4][2]uint32 // bit offset and number of bits in R, G, B and A
}

func (f frameLayout) valid() bool {
	if f.x < 0 || f.y < 0 || f.x > 4096 || f.y > 4096 || (f.bpp != 2 && f.bpp != 4) || f.stride > 32768 || f.stride < (f.x+width)*f.bpp || f.capacity > 32<<20 || f.capacity < (f.y+height)*f.stride {
		return false
	}
	for i, bits := range f.format {
		if bits[0] > 32 || bits[1] > 8 || bits[0]+bits[1] > uint32(8*f.bpp) || (i < 3 && bits[1] == 0) {
			return false
		}
	}
	return true
}

// Paint only the visible framebuffer page, including its actual pan offset.
func (f frameLayout) paint(buf []byte, im *image.RGBA) error {
	if !f.valid() || len(buf) < f.capacity || im.Rect != image.Rect(0, 0, width, height) {
		return errors.New("invalid screen buffer")
	}
	var lut [4][256]uint32
	for k, spec := range f.format {
		for v := range 256 {
			lut[k][v] = (uint32(v) >> (8 - spec[1])) << spec[0]
		}
	}
	for y := 0; y < height; y++ {
		at := (y+f.y)*f.stride + f.x*f.bpp
		row := im.Pix[y*im.Stride:]
		for x := 0; x < width; x++ {
			pix := row[x*4:]
			c := lut[0][pix[0]] | lut[1][pix[1]] | lut[2][pix[2]] | lut[3][pix[3]]
			if f.bpp == 2 {
				binary.LittleEndian.PutUint16(buf[at:], uint16(c))
			} else {
				binary.LittleEndian.PutUint32(buf[at:], c)
			}
			at += f.bpp
		}
	}
	return nil
}

// The R3 II can stop scanning out pixels across a power-down even when
// framebuffer memory survives. On wake, seed both pages with the new image
// and force a real flip. Return to the page used by the normal drawing path
// and by the launcher. Never copy row padding or assume extra video memory.
func (f frameLayout) presentWake(buf []byte, virtualHeight int, pan func(int) error) error {
	if !f.valid() || len(buf) < f.capacity || virtualHeight < f.y+height {
		return errors.New("invalid wake buffer")
	}
	if (f.y == 0 || f.y == height) && virtualHeight >= 2*height && f.capacity >= 2*height*f.stride {
		other := height - f.y
		for row := range height {
			src := (f.y+row)*f.stride + f.x*f.bpp
			dst := (other+row)*f.stride + f.x*f.bpp
			copy(buf[dst:dst+width*f.bpp], buf[src:src+width*f.bpp])
		}
		if err := pan(other); err != nil {
			return err
		}
	}
	return pan(f.y)
}
