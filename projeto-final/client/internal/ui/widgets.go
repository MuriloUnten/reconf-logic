package ui

import (
	"image/color"
	"strings"
	"unicode"

	"github.com/hajimehoshi/ebiten/v2"
	"github.com/hajimehoshi/ebiten/v2/inpututil"
	"github.com/hajimehoshi/ebiten/v2/text/v2"
	"github.com/hajimehoshi/ebiten/v2/vector"
)

type rect struct {
	x, y, w, h float32
}

func (r rect) contains(px, py float32) bool {
	return px >= r.x && px <= r.x+r.w && py >= r.y && py <= r.y+r.h
}

type textField struct {
	label   string
	value   string
	focused bool
	maxLen  int
	digits  bool
}

func (tf *textField) handleInput(r rect, mx, my float32, clicked bool) bool {
	if clicked {
		tf.focused = r.contains(mx, my)
	}
	if !tf.focused {
		return false
	}

	changed := false
	for _, ch := range ebiten.AppendInputChars(nil) {
		if len(tf.value) >= tf.maxLen {
			break
		}
		if tf.digits {
			if !unicode.IsDigit(ch) {
				continue
			}
		} else if unicode.IsControl(ch) || ch == ' ' {
			continue
		}
		tf.value += string(ch)
		changed = true
	}

	if inpututil.IsKeyJustPressed(ebiten.KeyBackspace) || repeatingKey(ebiten.KeyBackspace) {
		if len(tf.value) > 0 {
			tf.value = tf.value[:len(tf.value)-1]
			changed = true
		}
	}
	if inpututil.IsKeyJustPressed(ebiten.KeyEnter) || inpututil.IsKeyJustPressed(ebiten.KeyEscape) {
		tf.focused = false
	}
	return changed
}

func repeatingKey(k ebiten.Key) bool {
	d := inpututil.KeyPressDuration(k)
	return d >= 24 && d%3 == 0
}

func (tf *textField) draw(dst *ebiten.Image, r rect, assets *Assets, enabled bool) {
	bg := color.RGBA{0x1c, 0x22, 0x2a, 0xff}
	border := color.RGBA{0x3a, 0x45, 0x54, 0xff}
	textClr := color.RGBA{0xe6, 0xed, 0xf3, 0xff}
	if !enabled {
		bg = color.RGBA{0x17, 0x1b, 0x22, 0xff}
		textClr = color.RGBA{0x6e, 0x76, 0x81, 0xff}
	} else if tf.focused {
		border = color.RGBA{0x58, 0xa6, 0xff, 0xff}
	}

	vector.FillRect(dst, r.x, r.y, r.w, r.h, bg, false)
	vector.StrokeRect(dst, r.x, r.y, r.w, r.h, 1.5, border, false)

	display := tf.value
	if tf.focused && enabled {
		display += "_"
	}
	drawText(dst, assets.FontMono, 13, display, r.x+8, r.y+r.h/2, textClr, text.AlignStart, text.AlignCenter)
}

func drawButton(dst *ebiten.Image, r rect, label string, assets *Assets, bg, hover, fg color.Color, active, hovered, disabled bool) {
	fill := bg
	if disabled {
		fill = color.RGBA{0x22, 0x27, 0x2e, 0xff}
		fg = color.RGBA{0x6e, 0x76, 0x81, 0xff}
	} else if active {
		fill = hover
	} else if hovered {
		fill = hover
	}

	vector.FillRect(dst, r.x, r.y, r.w, r.h, fill, false)
	borderClr := color.RGBA{0x44, 0x4c, 0x56, 0xff}
	if active && !disabled {
		borderClr = color.RGBA{0x79, 0xc0, 0xff, 0xff}
	}
	vector.StrokeRect(dst, r.x, r.y, r.w, r.h, 1.5, borderClr, false)
	drawText(dst, assets.FontBold, 13, label, r.x+r.w/2, r.y+r.h/2, fg, text.AlignCenter, text.AlignCenter)
}

func drawText(dst *ebiten.Image, src *text.GoTextFaceSource, size float64, content string, x, y float32, clr color.Color, hAlign, vAlign text.Align) {
	if content == "" || src == nil {
		return
	}
	face := &text.GoTextFace{
		Source: src,
		Size:   size,
	}
	op := &text.DrawOptions{}
	op.GeoM.Translate(float64(x), float64(y))
	op.ColorScale.ScaleWithColor(clr)
	op.PrimaryAlign = hAlign
	op.SecondaryAlign = vAlign
	op.LineSpacing = size * 1.3
	text.Draw(dst, content, face, op)
}

func truncateText(s string, maxChars int) string {
	if len(s) <= maxChars {
		return s
	}
	if maxChars <= 3 {
		return s[:maxChars]
	}
	return strings.TrimSpace(s[:maxChars-3]) + "..."
}
