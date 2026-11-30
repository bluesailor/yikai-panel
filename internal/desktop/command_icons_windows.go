//go:build windows

package desktop

import (
	"bytes"
	"embed"
	"image"

	"github.com/lxn/walk"
	"github.com/srwiley/oksvg"
	"github.com/srwiley/rasterx"
)

//go:embed icons/*.svg
var commandSVGs embed.FS

var commandIconNames = map[string]string{
	"start":   "play",
	"stop":    "square",
	"refresh": "refresh-cw",
	"new":     "plus",
}

func commandIcon(command string) walk.Image {
	source, err := commandSVGs.ReadFile("icons/" + commandIconNames[command] + ".svg")
	if err != nil {
		return nil
	}
	ink := "#536780"
	if command == "start" || command == "new" {
		ink = "#315d8e"
	}
	const size, labelGap = 20, 4
	source = bytes.ReplaceAll(source, []byte("currentColor"), []byte(ink))
	icon, err := oksvg.ReadIconStream(bytes.NewReader(source), oksvg.StrictErrorMode)
	if err != nil {
		return nil
	}
	// Walk caches the painted result per DPI. Render at the requested device
	// pixel size so moving between monitors never enlarges an old bitmap.
	return walk.NewPaintFuncImagePixels(walk.Size{Width: size + labelGap, Height: size}, func(canvas *walk.Canvas, bounds walk.Rectangle) error {
		w, h := bounds.Width, bounds.Height
		pixels := image.NewRGBA(image.Rect(0, 0, w, h))
		// Keep the glyph square and reserve the trailing pixels for the label gap.
		icon.SetTarget(0, 0, float64(h), float64(h))
		icon.Draw(rasterx.NewDasher(w, h, rasterx.NewScannerGV(w, h, pixels, pixels.Bounds())), 1)
		bitmap, err := walk.NewBitmapFromImageForDPI(pixels, canvas.DPI())
		if err != nil {
			return err
		}
		defer bitmap.Dispose()
		return canvas.DrawBitmapWithOpacityPixels(bitmap, bounds, 255)
	})
}
