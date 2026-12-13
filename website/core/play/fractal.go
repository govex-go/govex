package play

import (
	"bytes"
	"encoding/base64"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"runtime"
	"sync"
	"time"
)

// The picture is 512 by 320 and people zoom by choosing one of 8 by 5 areas.
const (
	fractalWidth, fractalHeight = 512, 320
	ZoomCols, ZoomRows          = 8, 5
	maxDepth                    = 12
)

// View is the part of the Mandelbrot set being looked at.
type View struct {
	X, Y, Width float64
	Depth       int
}

// WholeSet shows all of it.
var WholeSet = View{X: -0.6, Width: 3.9}

// Into returns a view three times closer, centred on one of the areas.
func (v View) Into(area int) View {
	if v.Depth >= maxDepth {
		return v
	}
	step := v.Width / ZoomCols
	v.X += (float64(area%ZoomCols) - (ZoomCols-1)/2.0) * step
	v.Y += (float64(area/ZoomCols) - (ZoomRows-1)/2.0) * step
	v.Width /= 3
	v.Depth++
	return v
}

// Closer describes the zoom.
func (v View) Closer() string {
	n := 1
	for range v.Depth {
		n *= 3
	}
	return fmt.Sprintf("%dx", n)
}

// Picture is a finished image, ready for a src attribute.
type Picture struct {
	Src     string
	Took    time.Duration
	Workers int
}

var inks = color.Palette{
	color.RGBA{11, 17, 32, 255},
	color.RGBA{0, 45, 140, 255}, color.RGBA{0, 66, 200, 255}, color.RGBA{0, 87, 255, 255},
	color.RGBA{31, 130, 255, 255}, color.RGBA{0, 172, 255, 255}, color.RGBA{0, 212, 255, 255},
	color.RGBA{150, 236, 255, 255}, color.RGBA{255, 255, 255, 255}, color.RGBA{255, 232, 150, 255},
	color.RGBA{255, 210, 63, 255}, color.RGBA{255, 160, 68, 255}, color.RGBA{255, 107, 74, 255},
	color.RGBA{190, 60, 90, 255}, color.RGBA{90, 35, 110, 255}, color.RGBA{20, 30, 90, 255},
}

// Draw renders a view with one goroutine for each processor and encodes it as a PNG.
func Draw(v View) Picture {
	start := time.Now()
	img := image.NewPaletted(image.Rect(0, 0, fractalWidth, fractalHeight), inks)
	step := v.Width / fractalWidth
	limit := 90 + 45*v.Depth

	rows := make(chan int, fractalHeight)
	for y := range fractalHeight {
		rows <- y
	}
	close(rows)
	var pool sync.WaitGroup
	workers := runtime.GOMAXPROCS(0)
	for range workers {
		pool.Add(1)
		go func() {
			defer pool.Done()
			for y := range rows {
				cy := v.Y + (float64(y)-fractalHeight/2)*step
				line := img.Pix[y*img.Stride:]
				for x := range fractalWidth {
					line[x] = escape(v.X+(float64(x)-fractalWidth/2)*step, cy, limit)
				}
			}
		}()
	}
	pool.Wait()

	var out bytes.Buffer
	_ = png.Encode(&out, img) // Writing to memory cannot fail.
	return Picture{
		Src:     "data:image/png;base64," + base64.StdEncoding.EncodeToString(out.Bytes()),
		Took:    time.Since(start),
		Workers: workers,
	}
}

// escape returns the ink for one point: 0 inside the set, otherwise by how fast it leaves.
func escape(cx, cy float64, limit int) uint8 {
	var x, y float64
	for i := range limit {
		x2, y2 := x*x, y*y
		if x2+y2 > 4 {
			return uint8(1 + i%(len(inks)-1))
		}
		x, y = x2-y2+cx, 2*x*y+cy
	}
	return 0
}
