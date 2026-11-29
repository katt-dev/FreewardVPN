package main

import (
	"bytes"
	"image"
	"image/color"
	"image/draw"
	"image/png"
	"math"

	"github.com/go-telegram/bot"
	"github.com/go-telegram/bot/models"
	"github.com/skip2/go-qrcode"
)

// qrLayout is one size of the A4 card and the empty square left for the code.
// samples is how many points per side each pixel tests for smooth edges.
type qrLayout struct {
	card, logo      string
	left, top, size int
	samples         int
}

var (
	// qrChat is a square, easy to show from a phone or forward to a friend.
	// Cards are 2160 px square: Telegram keeps a photo sharp up to 2560 px, and
	// anything smaller comes back blurred and blocky after its compression.
	qrChat = qrLayout{card: "qr-card.png", logo: "media/qr-logo.png", left: 432, top: 412, size: 1296, samples: 3}
	// qrGift is the same square, dressed as a present.
	qrGift = qrLayout{card: "gift-card.png", logo: "media/qr-logo.png", left: 432, top: 412, size: 1296, samples: 3}
	// qrPrint is the A4 advertising poster at 300 dpi, with the person's own code.
	// It is white, so a home printer does not run out of ink on it.
	qrPrint = qrLayout{card: "poster-white.png", logo: "media/qr-logo-a4.png", left: 250, top: 2130, size: 1100, samples: 3}
)

// renderQR draws a code in the style of Telegram's: modules flow into each
// other, the corner eyes are soft squares, and the logo sits in a clearing cut
// out of the middle. The highest error correction pays for that clearing.
func renderQR(link, lang string, layout qrLayout) ([]byte, error) {
	code, err := qrcode.New(link, qrcode.High)
	if err != nil {
		return nil, err
	}
	code.DisableBorder = true

	card, err := loadPNG("media/" + lang + "/" + layout.card)
	if err != nil {
		return nil, err
	}
	logo, err := loadPNG(layout.logo)
	if err != nil {
		return nil, err
	}
	canvas := image.NewRGBA(card.Bounds())
	draw.Draw(canvas, canvas.Bounds(), card, image.Point{}, draw.Src)

	q := newQRShape(code.Bitmap())
	paintQR(canvas, q, layout)

	size := logo.Bounds().Size()
	corner := image.Pt(layout.left+(layout.size-size.X)/2, layout.top+(layout.size-size.Y)/2)
	draw.Draw(canvas, image.Rectangle{corner, corner.Add(size)}, logo, image.Point{}, draw.Over)

	var out bytes.Buffer
	if err := png.Encode(&out, canvas); err != nil {
		return nil, err
	}
	return out.Bytes(), nil
}

// qrShape answers one question: is this point of the code dark?
type qrShape struct {
	bits  [][]bool
	n     int
	clear int // first module of the central clearing, measured from each side
}

func newQRShape(bits [][]bool) *qrShape {
	n := len(bits)
	side := n / 4
	if side%2 != n%2 {
		side++
	}
	return &qrShape{bits: bits, n: n, clear: (n - side) / 2}
}

func (q *qrShape) dark(x, y int) bool {
	if x < 0 || y < 0 || x >= q.n || y >= q.n || q.inEye(x, y) || q.inClearing(x, y) {
		return false
	}
	return q.bits[y][x]
}

func (q *qrShape) inEye(x, y int) bool {
	left, right := x < 7, x >= q.n-7
	top, bottom := y < 7, y >= q.n-7
	return left && top || right && top || left && bottom
}

func (q *qrShape) inClearing(x, y int) bool {
	far := q.n - q.clear
	return x >= q.clear && x < far && y >= q.clear && y < far
}

// inside tests a point given in module units.
func (q *qrShape) inside(px, py float64) bool {
	for _, eye := range [][2]float64{{0, 0}, {float64(q.n - 7), 0}, {0, float64(q.n - 7)}} {
		ex, ey := px-eye[0], py-eye[1]
		if ex >= 0 && ey >= 0 && ex < 7 && ey < 7 {
			return inEyeShape(ex, ey)
		}
	}
	x, y := int(math.Floor(px)), int(math.Floor(py))
	u, v := px-float64(x), py-float64(y)

	// Work out which corner of the module this point is nearest to.
	dx, dy := -1, -1
	if u >= 0.5 {
		dx, u = 1, 1-u
	}
	if v >= 0.5 {
		dy, v = 1, 1-v
	}
	sideX, sideY := q.dark(x+dx, y), q.dark(x, y+dy)
	outsideArc := math.Hypot(0.5-u, 0.5-v) > 0.5

	if q.dark(x, y) {
		// An exposed corner is rounded off.
		return sideX || sideY || !outsideArc
	}
	// A corner between two dark neighbours is filled, so shapes flow together.
	return sideX && sideY && outsideArc && q.dark(x+dx, y+dy)
}

func inEyeShape(x, y float64) bool {
	ring := roundedBox(x, y, 0, 0, 7, 7, 2.2) && !roundedBox(x, y, 1, 1, 6, 6, 1.4)
	return ring || roundedBox(x, y, 2, 2, 5, 5, 0.9)
}

func roundedBox(x, y, x0, y0, x1, y1, r float64) bool {
	if x < x0 || y < y0 || x > x1 || y > y1 {
		return false
	}
	cx := math.Max(x0+r-x, x-(x1-r))
	cy := math.Max(y0+r-y, y-(y1-r))
	return cx <= 0 || cy <= 0 || math.Hypot(cx, cy) <= r
}

func paintQR(canvas *image.RGBA, q *qrShape, l qrLayout) {
	scale := float64(q.n) / float64(l.size)
	step := 1.0 / float64(l.samples)
	for py := range l.size {
		for px := range l.size {
			hits := 0
			for sy := range l.samples {
				for sx := range l.samples {
					mx := (float64(px) + (float64(sx)+0.5)*step) * scale
					my := (float64(py) + (float64(sy)+0.5)*step) * scale
					if q.inside(mx, my) {
						hits++
					}
				}
			}
			if hits == 0 {
				continue
			}
			blend(canvas, l.left+px, l.top+py, qrInk, float64(hits)/float64(l.samples*l.samples))
		}
	}
}

var qrInk = color.RGBA{14, 14, 16, 255}

func blend(canvas *image.RGBA, x, y int, ink color.RGBA, alpha float64) {
	under := canvas.RGBAAt(x, y)
	mix := func(a, b uint8) uint8 { return uint8(float64(a)*(1-alpha) + float64(b)*alpha) }
	canvas.SetRGBA(x, y, color.RGBA{mix(under.R, ink.R), mix(under.G, ink.G), mix(under.B, ink.B), 255})
}

func loadPNG(path string) (image.Image, error) {
	data, err := mediaFiles.ReadFile(path)
	if err != nil {
		return nil, err
	}
	return png.Decode(bytes.NewReader(data))
}

// sendQR shows the code in place of the banner, with whatever buttons fit.
func (c *chat) sendQR(link, caption string, rows ...[]button) {
	data, err := renderQR(link, c.lang, qrChat)
	if err != nil {
		c.fail("qr", err)
		return
	}
	c.image = data
	c.show(view{"connect", caption, keyboard(rows...)})
	c.image = nil
}

// sendPrintQR swaps the same message to the full page file. Telegram shrinks
// photos, so printing needs the picture as a document.
func (c *chat) sendPrintQR(link string) {
	data, err := renderQR(link, c.lang, qrPrint)
	if err != nil {
		c.fail("qr", err)
		return
	}
	if _, err := c.a.bot.EditMessageMedia(c.ctx, &bot.EditMessageMediaParams{
		ChatID:    c.id,
		MessageID: c.msgID,
		Media: &models.InputMediaDocument{
			Media:           "attach://freeward-a4.png",
			MediaAttachment: bytes.NewReader(data),
			Caption:         t(c.lang, "print_caption"),
			ParseMode:       models.ParseModeHTML,
		},
		ReplyMarkup: keyboard(row(c.back("ref_qr"))),
	}); err != nil {
		c.fail("qr file", err)
	}
}
