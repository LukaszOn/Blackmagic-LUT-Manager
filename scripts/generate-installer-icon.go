//go:build ignore

package main

import (
	"bytes"
	"encoding/binary"
	"image"
	"image/color"
	"image/png"
	"os"
)

// Same locally drawn monitor mark as desktopIcon; no downloaded artwork.
func main() {
	im := image.NewRGBA(image.Rect(0, 0, 64, 64))
	for y := 0; y < 64; y++ {
		for x := 0; x < 64; x++ {
			c := color.RGBA{28, 33, 41, 255}
			if x >= 10 && x < 54 && y >= 14 && y < 45 {
				c = color.RGBA{237, 182, 76, 255}
			}
			if x >= 14 && x < 50 && y >= 18 && y < 41 {
				c = color.RGBA{28, 33, 41, 255}
				if y >= 25 && y < 34 {
					switch {
					case x < 26:
						c = color.RGBA{209, 97, 104, 255}
					case x < 38:
						c = color.RGBA{103, 174, 149, 255}
					default:
						c = color.RGBA{113, 151, 211, 255}
					}
				}
			}
			if y >= 49 && y < 53 && x >= 23 && x < 41 {
				c = color.RGBA{237, 182, 76, 255}
			}
			im.SetRGBA(x, y, c)
		}
	}
	var payload bytes.Buffer
	if err := png.Encode(&payload, im); err != nil {
		panic(err)
	}
	icon := make([]byte, 22)
	binary.LittleEndian.PutUint16(icon[2:], 1)
	binary.LittleEndian.PutUint16(icon[4:], 1)
	icon[6], icon[7] = 64, 64
	binary.LittleEndian.PutUint16(icon[10:], 1)
	binary.LittleEndian.PutUint16(icon[12:], 32)
	binary.LittleEndian.PutUint32(icon[14:], uint32(payload.Len()))
	binary.LittleEndian.PutUint32(icon[18:], 22)
	if err := os.WriteFile("installer/LUTManager.ico", append(icon, payload.Bytes()...), 0644); err != nil {
		panic(err)
	}
}
