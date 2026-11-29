package main

import (
	"bytes"
	"image/png"
	"os"
	"testing"
)

func TestRenderQR(t *testing.T) {
	for _, lang := range []string{"ru", "en"} {
		for name, layout := range map[string]qrLayout{"chat": qrChat, "gift": qrGift, "print": qrPrint} {
			data, err := renderQR("https://t.me/FreewardVPN_bot?start=ref_123456789", lang, layout)
			if err != nil {
				t.Fatal(err)
			}
			img, err := png.Decode(bytes.NewReader(data))
			if err != nil {
				t.Fatal(err)
			}
			size := img.Bounds().Size()
			if ratio := float64(size.Y) / float64(size.X); name == "print" && (ratio < 1.41 || ratio > 1.42) {
				t.Errorf("the print file is not A4 shaped: %v", size)
			}
			if name != "print" && size.X != size.Y {
				t.Errorf("the chat card is not square: %v", size)
			}
			if dir := os.Getenv("FREEWARD_QR_OUT"); dir != "" {
				if err := os.WriteFile(dir+"/qr-"+name+"-"+lang+".png", data, 0o600); err != nil {
					t.Fatal(err)
				}
			}
		}
	}
}
