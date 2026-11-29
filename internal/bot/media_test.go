package main

import (
	"bytes"
	"image"
	"image/png"
	"io/fs"
	"math"
	"path"
	"strings"
	"testing"
)

// The rules every picture the bot sends must keep. Telegram keeps a photo
// sharp up to 2560 px on its long side and squeezes anything smaller into a
// blurry, blocky JPEG, so pictures are made that large, as PNG, with smooth
// edges. brand/source/make_media.py draws them this way.
var mediaSizes = map[string]image.Point{
	"qr-card.png":      {2160, 2160},
	"gift-card.png":    {2160, 2160},
	"poster-white.png": {2480, 3508}, // A4 at 300 dpi, sent as a file
}

var bannerSize = image.Point{2560, 900}

// edgeSoftness counts the in-between tones on each sharp step in brightness.
// Crisp, smoothed edges score about 0.6 to 1. Hard, stair-stepped edges score
// near 0, and a picture stretched from a smaller one scores 1.3 and up.
func edgeSoftness(img image.Image, alpha bool) float64 {
	b := img.Bounds()
	w := b.Dx()
	row := make([]float64, w)
	var mid, edges float64
	for y := b.Min.Y; y < b.Max.Y; y++ {
		for x := range w {
			r, g, bl, a := img.At(b.Min.X+x, y).RGBA()
			if alpha {
				row[x] = float64(a >> 8) // a logo's shape lives in its transparency
			} else {
				row[x] = 0.299*float64(r>>8) + 0.587*float64(g>>8) + 0.114*float64(bl>>8)
			}
		}
		for x, v := range row {
			left, right := 0.0, 0.0
			if x > 0 {
				left = math.Abs(v - row[x-1])
			}
			if x < w-1 {
				right = math.Abs(v - row[x+1])
			}
			// grey text is a flat fill, not an edge, so only tones on a slope count
			if v > 40 && v < 215 && (left > 8 || right > 8) {
				mid++
			}
			if left > 60 {
				edges++
			}
		}
	}
	return mid / (edges + 1)
}

func checkSharp(t *testing.T, name string, img image.Image, alpha bool) {
	t.Helper()
	switch soft := edgeSoftness(img, alpha); {
	case soft < 0.3:
		t.Errorf("%s has hard, pixelated edges (softness %.2f): draw it larger and scale down", name, soft)
	case soft > 1.15:
		t.Errorf("%s looks stretched from a smaller picture (softness %.2f): draw it at full size", name, soft)
	}
}

func TestMediaStaysSharpInTelegram(t *testing.T) {
	names := map[string][]string{}
	err := fs.WalkDir(mediaFiles, "media", func(p string, d fs.DirEntry, err error) error {
		if err != nil || d.IsDir() {
			return err
		}
		base := path.Base(p)
		if ext := strings.ToLower(path.Ext(p)); ext != ".png" {
			t.Errorf("%s: pictures must be PNG; Telegram compresses them once, a JPEG would be compressed twice", p)
			return nil
		}
		data, err := mediaFiles.ReadFile(p)
		if err != nil {
			return err
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Errorf("%s: %v", p, err)
			return nil
		}
		size := img.Bounds().Size()
		lang := path.Base(path.Dir(p))
		if lang == "media" { // the logos placed inside codes
			checkSharp(t, p, img, true)
			return nil
		}
		names[lang] = append(names[lang], base)
		want, fixed := mediaSizes[base]
		if !fixed {
			want = bannerSize
		}
		if size != want {
			t.Errorf("%s is %v, must be %v", p, size, want)
		}
		checkSharp(t, p, img, false)
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if strings.Join(names["ru"], ",") != strings.Join(names["en"], ",") {
		t.Errorf("ru and en need the same pictures:\nru %v\nen %v", names["ru"], names["en"])
	}
}

func TestDrawnCodesStaySharp(t *testing.T) {
	for name, layout := range map[string]qrLayout{"chat": qrChat, "gift": qrGift, "print": qrPrint} {
		data, err := renderQR("https://t.me/test_bot?start=ref_abcdefghij", "ru", layout)
		if err != nil {
			t.Fatal(err)
		}
		img, err := png.Decode(bytes.NewReader(data))
		if err != nil {
			t.Fatal(err)
		}
		checkSharp(t, name+" code", img, false)
	}
}

func TestSharpnessCheckCatchesJaggedPictures(t *testing.T) {
	jagged := image.NewGray(image.Rect(0, 0, 400, 400))
	for y := range 400 {
		for x := range 400 {
			if (x-200)*(x-200)+(y-200)*(y-200) > 150*150 {
				jagged.Pix[y*400+x] = 255 // a circle with no smoothing at all
			}
		}
	}
	if soft := edgeSoftness(jagged, false); soft >= 0.3 {
		t.Errorf("a stair-stepped circle passed with softness %.2f", soft)
	}
	stretched := image.NewGray(image.Rect(0, 0, 400, 400))
	for y := range 400 {
		for x := range 400 {
			// a soft edge eight pixels wide, the way a 4x enlargement looks
			stretched.Pix[y*400+x] = uint8(max(0, min(255, (x-196)*32)))
		}
	}
	if soft := edgeSoftness(stretched, false); soft <= 1.15 && soft >= 0.3 {
		t.Errorf("a stretched edge passed with softness %.2f", soft)
	}
}
