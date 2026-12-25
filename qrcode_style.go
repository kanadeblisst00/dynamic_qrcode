package main

import (
	"bytes"
	"image"
	"image/color"
	"image/png"
	"math"
	"slices"
	"sync"

	"github.com/skip2/go-qrcode"
)

const (
	qrStyleWeChat  = "wechat"
	qrStyleEmerald = "emerald"
	qrStyleDots    = "dots"
	qrStyleAmber   = "amber"
	qrStyleCoral   = "coral"

	qrStyleRenderRevision = "v2"
	defaultGroupQRSize    = 600
	previewQRSize         = 240
	previewQRContent      = "https://weixin.qq.com/g/AQYA-Mashu-Group-Preview-Demo"
)

var validQRStyles = []string{"", qrStyleWeChat, qrStyleEmerald, qrStyleDots, qrStyleAmber, qrStyleCoral}

var qrPreviewCache sync.Map // map[string][]byte

func normalizeQRStyle(style string) string {
	switch style {
	case qrStyleEmerald, qrStyleDots, qrStyleAmber, qrStyleCoral:
		return style
	default:
		return qrStyleWeChat
	}
}

func qrStyleAssetTag(style string) string {
	return normalizeQRStyle(style) + ":" + qrStyleRenderRevision
}

func isValidQRStyle(style string) bool {
	return slices.Contains(validQRStyles, style)
}

func clamp01(v float64) float64 {
	if v <= 0 {
		return 0
	}
	if v >= 1 {
		return 1
	}
	return v
}

func lerpColor(a, b color.RGBA, t float64) color.RGBA {
	t = clamp01(t)
	return color.RGBA{
		R: uint8(math.Round(float64(a.R)*(1-t) + float64(b.R)*t)),
		G: uint8(math.Round(float64(a.G)*(1-t) + float64(b.G)*t)),
		B: uint8(math.Round(float64(a.B)*(1-t) + float64(b.B)*t)),
		A: 255,
	}
}

func blendRGBA(dst *image.RGBA, x, y int, src color.RGBA, alpha float64) {
	if alpha <= 0 || x < 0 || y < 0 || x >= dst.Bounds().Dx() || y >= dst.Bounds().Dy() {
		return
	}
	off := dst.PixOffset(x, y)
	if alpha >= 1 {
		dst.Pix[off] = src.R
		dst.Pix[off+1] = src.G
		dst.Pix[off+2] = src.B
		dst.Pix[off+3] = 255
		return
	}
	inv := 1 - alpha
	dst.Pix[off] = uint8(math.Round(float64(dst.Pix[off])*inv + float64(src.R)*alpha))
	dst.Pix[off+1] = uint8(math.Round(float64(dst.Pix[off+1])*inv + float64(src.G)*alpha))
	dst.Pix[off+2] = uint8(math.Round(float64(dst.Pix[off+2])*inv + float64(src.B)*alpha))
	dst.Pix[off+3] = 255
}

func sdRoundedBox(px, py, bx, by, r float64) float64 {
	qx := math.Abs(px) - (bx - r)
	qy := math.Abs(py) - (by - r)
	out := math.Hypot(math.Max(qx, 0), math.Max(qy, 0))
	in := math.Min(math.Max(qx, qy), 0)
	return out + in - r
}

func sdRoundedBoxPerCorner(px, py, bx, by, rTL, rTR, rBR, rBL float64) float64 {
	var r float64
	if px < 0 {
		if py < 0 {
			r = rTL
		} else {
			r = rBL
		}
	} else {
		if py < 0 {
			r = rTR
		} else {
			r = rBR
		}
	}
	return sdRoundedBox(px, py, bx, by, r)
}

func sdEllipse(px, py, cx, cy, rx, ry float64) float64 {
	dx := (px - cx) / rx
	dy := (py - cy) / ry
	k0 := math.Hypot(dx, dy)
	if k0 < 1e-9 {
		return -math.Min(rx, ry)
	}
	k1 := math.Hypot(dx/rx, dy/ry)
	return k0 * (k0 - 1.0) / k1
}

func sdTriangle(px, py, ax, ay, bx, by, cx, cy float64) float64 {
	e0x, e0y := bx-ax, by-ay
	e1x, e1y := cx-bx, cy-by
	e2x, e2y := ax-cx, ay-cy

	v0x, v0y := px-ax, py-ay
	v1x, v1y := px-bx, py-by
	v2x, v2y := px-cx, py-cy

	t0 := clamp01((v0x*e0x + v0y*e0y) / (e0x*e0x + e0y*e0y))
	t1 := clamp01((v1x*e1x + v1y*e1y) / (e1x*e1x + e1y*e1y))
	t2 := clamp01((v2x*e2x + v2y*e2y) / (e2x*e2x + e2y*e2y))

	pq0x, pq0y := v0x-e0x*t0, v0y-e0y*t0
	pq1x, pq1y := v1x-e1x*t1, v1y-e1y*t1
	pq2x, pq2y := v2x-e2x*t2, v2y-e2y*t2

	s := 1.0
	if e0x*e2y-e0y*e2x < 0 {
		s = -1.0
	}
	d0x, d0y := pq0x*pq0x+pq0y*pq0y, s*(v0x*e0y-v0y*e0x)
	d1x, d1y := pq1x*pq1x+pq1y*pq1y, s*(v1x*e1y-v1y*e1x)
	d2x, d2y := pq2x*pq2x+pq2y*pq2y, s*(v2x*e2y-v2y*e2x)

	dx := math.Min(d0x, math.Min(d1x, d2x))
	dy := math.Min(d0y, math.Min(d1y, d2y))
	dist := math.Sqrt(dx)
	if dy > 0 {
		return -dist
	}
	return dist
}

func sdCircle(px, py, cx, cy, r float64) float64 {
	return math.Hypot(px-cx, py-cy) - r
}

func inFinderPattern(r, c, n int) bool {
	return (r < 7 && c < 7) || (r < 7 && c >= n-7) || (r >= n-7 && c < 7)
}

func centerHoleModules(n int) int {
	// Keep odd so the icon hole aligns symmetrically with odd QR matrix dimensions (4*V+17).
	// Target ~21% of matrix width (~4.5% of matrix area), well within High (30%) error correction.
	h := int(math.Round(float64(n) * 0.215))
	if h%2 == 0 {
		if float64(h+1) <= float64(n)*0.242 {
			h++
		} else {
			h--
		}
	}
	if h < 5 {
		h = 5
	}
	return h
}

func inCenterHole(r, c, n, hole int) bool {
	if hole <= 0 {
		return false
	}
	mid := n / 2
	half := hole / 2
	return r >= mid-half && r <= mid+half && c >= mid-half && c <= mid+half
}

type moduleShape uint8

const (
	shapeConnected moduleShape = iota // 4-way smooth connected blocks (wechat)
	shapeLeafBars                     // horizontal fluid bars + asymmetric leaf drops (emerald)
	shapeDots                         // crisp circular dots (dots)
	shapeTiles                        // separated architectural rounded tiles (amber)
	shapeVertical                     // vertical capsule bars (coral)
)

type badgeStyle uint8

const (
	badgeSquare     badgeStyle = iota // classic rounded square (wechat, dots)
	badgeDoubleRing                   // outer emerald halo ring + inner green badge (emerald)
	badgeGoldTrim                     // dark obsidian square with inner gold trim line (amber)
	badgeCircle                       // circular gradient medallion (coral)
)

type finderPos uint8

const (
	finderTL finderPos = iota
	finderTR
	finderBL
)

type qrTheme struct {
	shape             moduleShape
	badge             badgeStyle
	moduleStart       color.RGBA
	moduleEnd         color.RGBA
	finderRingColor   color.RGBA
	finderCoreColor   color.RGBA
	finderOuterR      float64
	finderInnerR      float64
	finderCoreR       float64
	finderLeafInward  bool // three rounded corners + sharp corner facing QR center
	finderSharpOuterR float64
	finderSharpInnerR float64
	finderSharpCoreR  float64
	moduleCornerR     float64
	badgeStart        color.RGBA
	badgeEnd          color.RGBA
	badgeAccent       color.RGBA
	badgeIconColor    color.RGBA
	badgeCornerFrac   float64
}

func getQRTheme(style string) qrTheme {
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	switch normalizeQRStyle(style) {
	case qrStyleEmerald:
		return qrTheme{
			shape:             shapeLeafBars,
			badge:             badgeDoubleRing,
			moduleStart:       color.RGBA{R: 6, G: 95, B: 70, A: 255},   // #065F46 deep jade
			moduleEnd:         color.RGBA{R: 13, G: 159, B: 104, A: 255}, // #0D9F68 fresh emerald
			finderRingColor:   color.RGBA{R: 6, G: 95, B: 70, A: 255},
			finderCoreColor:   color.RGBA{R: 7, G: 193, B: 96, A: 255}, // #07C160 WeChat green
			finderOuterR:      1.30,
			finderInnerR:      0.68,
			finderCoreR:       0.68,
			finderLeafInward:  true,
			finderSharpOuterR: 0.24,
			finderSharpInnerR: 0.14,
			finderSharpCoreR:  0.16,
			badgeStart:        color.RGBA{R: 20, G: 208, B: 108, A: 255}, // #14D06C
			badgeEnd:          color.RGBA{R: 5, G: 158, B: 82, A: 255},   // #059E52
			badgeAccent:       color.RGBA{R: 16, G: 185, B: 129, A: 255}, // #10B981 outer halo ring
			badgeIconColor:    white,
			badgeCornerFrac:   0.32,
		}
	case qrStyleDots:
		return qrTheme{
			shape:           shapeDots,
			badge:           badgeSquare,
			moduleStart:     color.RGBA{R: 15, G: 41, B: 74, A: 255},  // #0F294A deep indigo
			moduleEnd:       color.RGBA{R: 13, G: 118, B: 118, A: 255}, // #0D7676 tech teal
			finderRingColor: color.RGBA{R: 15, G: 45, B: 82, A: 255},
			finderCoreColor: color.RGBA{R: 14, G: 124, B: 123, A: 255},
			finderOuterR:    1.32,
			finderInnerR:    0.72,
			finderCoreR:     0.70,
			badgeStart:      color.RGBA{R: 18, G: 58, B: 102, A: 255},
			badgeEnd:        color.RGBA{R: 15, G: 118, B: 110, A: 255},
			badgeIconColor:  white,
			badgeCornerFrac: 0.34,
		}
	case qrStyleAmber:
		return qrTheme{
			shape:           shapeTiles,
			badge:           badgeGoldTrim,
			moduleStart:     color.RGBA{R: 35, G: 21, B: 11, A: 255},  // #23150B deep espresso
			moduleEnd:       color.RGBA{R: 154, G: 91, B: 10, A: 255}, // #9A5B0A antique bronze gold
			finderRingColor: color.RGBA{R: 35, G: 21, B: 11, A: 255},
			finderCoreColor: color.RGBA{R: 196, G: 127, B: 8, A: 255}, // #C47F08 warm amber gold
			finderOuterR:    0.42,
			finderInnerR:    0.20,
			finderCoreR:     0.24,
			badgeStart:      color.RGBA{R: 34, G: 24, B: 16, A: 255},  // #221810 obsidian
			badgeEnd:        color.RGBA{R: 16, G: 11, B: 7, A: 255},   // #100B07
			badgeAccent:     color.RGBA{R: 226, G: 168, B: 59, A: 255}, // #E2A83B gold trim
			badgeIconColor:  color.RGBA{R: 255, G: 249, B: 235, A: 255},
			badgeCornerFrac: 0.24,
		}
	case qrStyleCoral:
		return qrTheme{
			shape:           shapeVertical,
			badge:           badgeCircle,
			moduleStart:     color.RGBA{R: 109, G: 29, B: 76, A: 255}, // #6D1D4C deep plum
			moduleEnd:       color.RGBA{R: 217, G: 70, B: 62, A: 255}, // #D9463E coral red
			finderRingColor: color.RGBA{R: 109, G: 29, B: 76, A: 255},
			finderCoreColor: color.RGBA{R: 224, G: 90, B: 58, A: 255}, // #E05A3A sunset coral
			finderOuterR:    1.32,
			finderInnerR:    0.72,
			finderCoreR:     0.70,
			badgeStart:      color.RGBA{R: 124, G: 29, B: 78, A: 255}, // #7C1D4E
			badgeEnd:        color.RGBA{R: 224, G: 90, B: 58, A: 255}, // #E05A3A
			badgeIconColor:  white,
			badgeCornerFrac: 1.0,
		}
	default: // qrStyleWeChat
		return qrTheme{
			shape:           shapeConnected,
			badge:           badgeSquare,
			moduleStart:     color.RGBA{R: 0, G: 0, B: 0, A: 255},
			moduleEnd:       color.RGBA{R: 0, G: 0, B: 0, A: 255},
			finderRingColor: color.RGBA{R: 0, G: 0, B: 0, A: 255},
			finderCoreColor: color.RGBA{R: 0, G: 0, B: 0, A: 255},
			finderOuterR:    0.92,
			finderInnerR:    0.45,
			finderCoreR:     0.32,
			moduleCornerR:   0.32,
			badgeStart:      color.RGBA{R: 12, G: 14, B: 18, A: 255},
			badgeEnd:        color.RGBA{R: 0, G: 0, B: 0, A: 255},
			badgeIconColor:  white,
			badgeCornerFrac: 0.26,
		}
	}
}

func leafRadii(pos finderPos, roundR, sharpR float64) (tl, tr, br, bl float64) {
	tl, tr, br, bl = roundR, roundR, roundR, roundR
	switch pos {
	case finderTL:
		br = sharpR
	case finderTR:
		bl = sharpR
	case finderBL:
		tr = sharpR
	}
	return
}

func drawStyledFinderPattern(img *image.RGBA, cx, cy, cell float64, pos finderPos, th qrTheme) {
	outerHalf := 3.5 * cell
	innerHalf := 2.5 * cell
	coreHalf := 1.5 * cell

	oTL, oTR, oBR, oBL := th.finderOuterR*cell, th.finderOuterR*cell, th.finderOuterR*cell, th.finderOuterR*cell
	iTL, iTR, iBR, iBL := th.finderInnerR*cell, th.finderInnerR*cell, th.finderInnerR*cell, th.finderInnerR*cell
	cTL, cTR, cBR, cBL := th.finderCoreR*cell, th.finderCoreR*cell, th.finderCoreR*cell, th.finderCoreR*cell
	if th.finderLeafInward {
		oTL, oTR, oBR, oBL = leafRadii(pos, th.finderOuterR*cell, th.finderSharpOuterR*cell)
		iTL, iTR, iBR, iBL = leafRadii(pos, th.finderInnerR*cell, th.finderSharpInnerR*cell)
		cTL, cTR, cBR, cBL = leafRadii(pos, th.finderCoreR*cell, th.finderSharpCoreR*cell)
	}

	minX := int(math.Floor(cx - outerHalf - 2))
	maxX := int(math.Ceil(cx + outerHalf + 2))
	minY := int(math.Floor(cy - outerHalf - 2))
	maxY := int(math.Ceil(cy + outerHalf + 2))

	for y := minY; y <= maxY; y++ {
		py := float64(y) + 0.5 - cy
		for x := minX; x <= maxX; x++ {
			px := float64(x) + 0.5 - cx
			dOuter := sdRoundedBoxPerCorner(px, py, outerHalf, outerHalf, oTL, oTR, oBR, oBL)
			dInner := sdRoundedBoxPerCorner(px, py, innerHalf, innerHalf, iTL, iTR, iBR, iBL)
			dRing := math.Max(dOuter, -dInner)
			if alpha := clamp01(0.5 - dRing); alpha > 0 {
				blendRGBA(img, x, y, th.finderRingColor, alpha)
			}
			dCore := sdRoundedBoxPerCorner(px, py, coreHalf, coreHalf, cTL, cTR, cBR, cBL)
			if alpha := clamp01(0.5 - dCore); alpha > 0 {
				blendRGBA(img, x, y, th.finderCoreColor, alpha)
			}
		}
	}
}

func drawStyledDataModule(img *image.RGBA, cx, cy, cell, origin, matrixSpan float64, up, down, left, right bool, th qrTheme) {
	half := 0.5 * cell
	const seamPad = 0.65

	gradColor := func(x, y int) color.RGBA {
		t := ((float64(x) + 0.5 - origin) + (float64(y) + 0.5 - origin)) / (2 * matrixSpan)
		return lerpColor(th.moduleStart, th.moduleEnd, t)
	}

	switch th.shape {
	case shapeDots:
		dotR := 0.465 * cell
		minX, maxX := int(math.Floor(cx-half-1)), int(math.Ceil(cx+half+1))
		minY, maxY := int(math.Floor(cy-half-1)), int(math.Ceil(cy+half+1))
		for y := minY; y <= maxY; y++ {
			py := float64(y) + 0.5 - cy
			for x := minX; x <= maxX; x++ {
				px := float64(x) + 0.5 - cx
				if alpha := clamp01(0.5 - sdCircle(px, py, 0, 0, dotR)); alpha > 0 {
					blendRGBA(img, x, y, gradColor(x, y), alpha)
				}
			}
		}

	case shapeTiles:
		tileHalf := 0.43 * cell
		tileR := 0.17 * cell
		minX, maxX := int(math.Floor(cx-tileHalf-1)), int(math.Ceil(cx+tileHalf+1))
		minY, maxY := int(math.Floor(cy-tileHalf-1)), int(math.Ceil(cy+tileHalf+1))
		for y := minY; y <= maxY; y++ {
			py := float64(y) + 0.5 - cy
			for x := minX; x <= maxX; x++ {
				px := float64(x) + 0.5 - cx
				if alpha := clamp01(0.5 - sdRoundedBox(px, py, tileHalf, tileHalf, tileR)); alpha > 0 {
					blendRGBA(img, x, y, gradColor(x, y), alpha)
				}
			}
		}

	case shapeLeafBars:
		// Horizontal fluid bars with subtle vertical breathing gaps and asymmetric jade leaf drops.
		x0, x1 := cx-half, cx+half
		barHalfY := 0.425 * cell
		if left {
			x0 -= seamPad
		}
		if right {
			x1 += seamPad
		}
		boxCX := (x0 + x1) * 0.5
		bx := (x1 - x0) * 0.5
		rTL, rTR, rBR, rBL := 0.0, 0.0, 0.0, 0.0
		switch {
		case !left && !right:
			// Asymmetric jade leaf droplet (top-left & bottom-right rounded, opposite corners crisp).
			rTL, rBR = 0.42*cell, 0.42*cell
			rTR, rBL = 0.12*cell, 0.12*cell
		case !left && right:
			rTL, rBL = 0.42*cell, 0.22*cell
		case left && !right:
			rTR, rBR = 0.22*cell, 0.42*cell
		}
		minX, maxX := int(math.Floor(x0-1)), int(math.Ceil(x1+1))
		minY, maxY := int(math.Floor(cy-barHalfY-1)), int(math.Ceil(cy+barHalfY+1))
		for y := minY; y <= maxY; y++ {
			py := float64(y) + 0.5 - cy
			for x := minX; x <= maxX; x++ {
				px := float64(x) + 0.5 - boxCX
				d := sdRoundedBoxPerCorner(px, py, bx, barHalfY, rTL, rTR, rBR, rBL)
				if alpha := clamp01(0.5 - d); alpha > 0 {
					blendRGBA(img, x, y, gradColor(x, y), alpha)
				}
			}
		}

	case shapeVertical:
		// Vertical rhythm capsule bars with crisp horizontal breathing gaps.
		barHalfX := 0.425 * cell
		y0, y1 := cy-half, cy+half
		if up {
			y0 -= seamPad
		}
		if down {
			y1 += seamPad
		}
		boxCY := (y0 + y1) * 0.5
		by := (y1 - y0) * 0.5
		capR := barHalfX
		rTL, rTR, rBR, rBL := 0.0, 0.0, 0.0, 0.0
		if !up {
			rTL, rTR = capR, capR
		}
		if !down {
			rBL, rBR = capR, capR
		}
		minX, maxX := int(math.Floor(cx-barHalfX-1)), int(math.Ceil(cx+barHalfX+1))
		minY, maxY := int(math.Floor(y0-1)), int(math.Ceil(y1+1))
		for y := minY; y <= maxY; y++ {
			py := float64(y) + 0.5 - boxCY
			for x := minX; x <= maxX; x++ {
				px := float64(x) + 0.5 - cx
				d := sdRoundedBoxPerCorner(px, py, barHalfX, by, rTL, rTR, rBR, rBL)
				if alpha := clamp01(0.5 - d); alpha > 0 {
					blendRGBA(img, x, y, gradColor(x, y), alpha)
				}
			}
		}

	default: // shapeConnected
		x0, x1 := cx-half, cx+half
		y0, y1 := cy-half, cy+half
		if left {
			x0 -= seamPad
		}
		if right {
			x1 += seamPad
		}
		if up {
			y0 -= seamPad
		}
		if down {
			y1 += seamPad
		}
		boxCX, boxCY := (x0+x1)*0.5, (y0+y1)*0.5
		bx, by := (x1-x0)*0.5, (y1-y0)*0.5
		r := th.moduleCornerR * cell
		rTL, rTR, rBR, rBL := 0.0, 0.0, 0.0, 0.0
		if !up && !left {
			rTL = r
		}
		if !up && !right {
			rTR = r
		}
		if !down && !right {
			rBR = r
		}
		if !down && !left {
			rBL = r
		}
		minX, maxX := int(math.Floor(x0-1)), int(math.Ceil(x1+1))
		minY, maxY := int(math.Floor(y0-1)), int(math.Ceil(y1+1))
		for y := minY; y <= maxY; y++ {
			py := float64(y) + 0.5 - boxCY
			for x := minX; x <= maxX; x++ {
				px := float64(x) + 0.5 - boxCX
				d := sdRoundedBoxPerCorner(px, py, bx, by, rTL, rTR, rBR, rBL)
				if alpha := clamp01(0.5 - d); alpha > 0 {
					blendRGBA(img, x, y, gradColor(x, y), alpha)
				}
			}
		}
	}
}

func paintDualChatBubbles(col, bg, iconColor color.RGBA, u, v, pxScale float64) color.RGBA {
	// Large back chat bubble (top-left) + tail.
	dBigBody := sdEllipse(u, v, -0.17, -0.13, 0.54, 0.44)
	dBigTail := sdTriangle(u, v, -0.50, 0.14, -0.28, 0.24, -0.54, 0.34)
	dBig := math.Min(dBigBody, dBigTail) * pxScale
	col = lerpColor(col, iconColor, clamp01(0.5-dBig))

	// Big bubble eyes.
	dBigEyes := math.Min(
		sdCircle(u, v, -0.35, -0.21, 0.072),
		sdCircle(u, v, 0.01, -0.21, 0.072),
	) * pxScale
	col = lerpColor(col, bg, clamp01(0.5-dBigEyes))

	// Separator halo behind front smaller bubble.
	dSmallHaloBody := sdEllipse(u, v, 0.24, 0.20, 0.495, 0.415)
	dSmallHaloTail := sdTriangle(u, v, 0.33, 0.48, 0.56, 0.36, 0.62, 0.60)
	dSmallHalo := math.Min(dSmallHaloBody, dSmallHaloTail) * pxScale
	col = lerpColor(col, bg, clamp01(0.5-dSmallHalo))

	// Front smaller chat bubble (bottom-right) + tail.
	dSmallBody := sdEllipse(u, v, 0.24, 0.20, 0.43, 0.35)
	dSmallTail := sdTriangle(u, v, 0.36, 0.44, 0.52, 0.35, 0.56, 0.54)
	dSmall := math.Min(dSmallBody, dSmallTail) * pxScale
	col = lerpColor(col, iconColor, clamp01(0.5-dSmall))

	// Small bubble eyes.
	dSmallEyes := math.Min(
		sdCircle(u, v, 0.10, 0.14, 0.060),
		sdCircle(u, v, 0.38, 0.14, 0.060),
	) * pxScale
	col = lerpColor(col, bg, clamp01(0.5-dSmallEyes))

	return col
}

func weChatBadgeColor(u, v, pxScale float64, th qrTheme) (color.RGBA, float64) {
	white := color.RGBA{R: 255, G: 255, B: 255, A: 255}
	bgT := clamp01((u + v + 2.0) / 4.0)
	bg := lerpColor(th.badgeStart, th.badgeEnd, bgT)

	switch th.badge {
	case badgeCircle:
		dOuter := sdCircle(u, v, 0, 0, 1.0) * pxScale
		alpha := clamp01(0.5 - dOuter)
		if alpha <= 0 {
			return white, 0
		}
		// Scale icon slightly inward so bubbles sit comfortably inside the circular medallion.
		col := paintDualChatBubbles(bg, bg, th.badgeIconColor, u*1.08, v*1.08, pxScale/1.08)
		return col, alpha

	case badgeDoubleRing:
		dOuter := sdRoundedBox(u, v, 1.0, 1.0, th.badgeCornerFrac) * pxScale
		alpha := clamp01(0.5 - dOuter)
		if alpha <= 0 {
			return white, 0
		}
		// Crisp emerald outer ring -> thin white air gap -> glowing inner green square.
		dGap := sdRoundedBox(u, v, 0.92, 0.92, th.badgeCornerFrac*0.90) * pxScale
		dInner := sdRoundedBox(u, v, 0.85, 0.85, th.badgeCornerFrac*0.82) * pxScale
		col := th.badgeAccent
		col = lerpColor(col, white, clamp01(0.5-dGap))
		innerMix := clamp01(0.5 - dInner)
		if innerMix > 0 {
			innerCol := paintDualChatBubbles(bg, bg, th.badgeIconColor, u/0.85, v/0.85, pxScale*0.85)
			col = lerpColor(col, innerCol, innerMix)
		}
		return col, alpha

	case badgeGoldTrim:
		dOuter := sdRoundedBox(u, v, 1.0, 1.0, th.badgeCornerFrac) * pxScale
		alpha := clamp01(0.5 - dOuter)
		if alpha <= 0 {
			return white, 0
		}
		col := bg
		dTrimOut := sdRoundedBox(u, v, 0.87, 0.87, th.badgeCornerFrac*0.82) * pxScale
		dTrimIn := sdRoundedBox(u, v, 0.81, 0.81, th.badgeCornerFrac*0.75) * pxScale
		dTrim := math.Max(dTrimOut, -dTrimIn)
		col = lerpColor(col, th.badgeAccent, clamp01(0.5-dTrim))
		col = paintDualChatBubbles(col, bg, th.badgeIconColor, u*1.12, v*1.12, pxScale/1.12)
		return col, alpha

	default: // badgeSquare
		dBadge := sdRoundedBox(u, v, 1.0, 1.0, th.badgeCornerFrac) * pxScale
		alpha := clamp01(0.5 - dBadge)
		if alpha <= 0 {
			return white, 0
		}
		col := paintDualChatBubbles(bg, bg, th.badgeIconColor, u, v, pxScale)
		return col, alpha
	}
}

func drawCenterWeChatIcon(img *image.RGBA, center, badgeHalf float64, th qrTheme) {
	minX := int(math.Floor(center - badgeHalf - 2))
	maxX := int(math.Ceil(center + badgeHalf + 2))
	minY := int(math.Floor(center - badgeHalf - 2))
	maxY := int(math.Ceil(center + badgeHalf + 2))

	for y := minY; y <= maxY; y++ {
		v := (float64(y) + 0.5 - center) / badgeHalf
		for x := minX; x <= maxX; x++ {
			u := (float64(x) + 0.5 - center) / badgeHalf
			col, alpha := weChatBadgeColor(u, v, badgeHalf, th)
			if alpha > 0 {
				blendRGBA(img, x, y, col, alpha)
			}
		}
	}
}

// encodeStyledGroupQR renders a styled Level-H QR code PNG for a group project:
// "wechat" (default), "emerald", "dots", "amber", or "coral".
func encodeStyledGroupQR(content, style string, size int) ([]byte, error) {
	if size <= 0 {
		size = defaultGroupQRSize
	}
	th := getQRTheme(style)
	qr, err := qrcode.New(content, qrcode.High)
	if err != nil {
		return nil, err
	}
	qr.DisableBorder = true
	bitmap := qr.Bitmap()
	n := len(bitmap)

	const quietModules = 3.0
	cell := float64(size) / (float64(n) + 2*quietModules)
	origin := quietModules * cell
	matrixSpan := float64(n) * cell
	hole := centerHoleModules(n)

	img := image.NewRGBA(image.Rect(0, 0, size, size))
	for i := 0; i < len(img.Pix); i += 4 {
		img.Pix[i] = 255
		img.Pix[i+1] = 255
		img.Pix[i+2] = 255
		img.Pix[i+3] = 255
	}

	isDataBlack := func(r, c int) bool {
		if r < 0 || c < 0 || r >= n || c >= n {
			return false
		}
		if inFinderPattern(r, c, n) || inCenterHole(r, c, n, hole) {
			return false
		}
		return bitmap[r][c]
	}

	for r := 0; r < n; r++ {
		cy := origin + (float64(r)+0.5)*cell
		for c := 0; c < n; c++ {
			if !isDataBlack(r, c) {
				continue
			}
			cx := origin + (float64(c)+0.5)*cell
			drawStyledDataModule(
				img, cx, cy, cell, origin, matrixSpan,
				isDataBlack(r-1, c),
				isDataBlack(r+1, c),
				isDataBlack(r, c-1),
				isDataBlack(r, c+1),
				th,
			)
		}
	}

	drawStyledFinderPattern(img, origin+3.5*cell, origin+3.5*cell, cell, finderTL, th)
	drawStyledFinderPattern(img, origin+(float64(n)-3.5)*cell, origin+3.5*cell, cell, finderTR, th)
	drawStyledFinderPattern(img, origin+3.5*cell, origin+(float64(n)-3.5)*cell, cell, finderBL, th)

	badgeHalf := (float64(hole)/2.0 - 0.35) * cell
	drawCenterWeChatIcon(img, float64(size)/2.0, badgeHalf, th)

	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		return nil, err
	}
	return buf.Bytes(), nil
}

func qrStylePreviewPNG(style string) ([]byte, bool) {
	if style == "" || !isValidQRStyle(style) {
		return nil, false
	}
	if cached, ok := qrPreviewCache.Load(style); ok {
		return cached.([]byte), true
	}
	pngBytes, err := encodeStyledGroupQR(previewQRContent, style, previewQRSize)
	if err != nil {
		return nil, false
	}
	qrPreviewCache.Store(style, pngBytes)
	return pngBytes, true
}
