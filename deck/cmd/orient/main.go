// orient — draws an upright landscape frame using the fb rotation layer, so the
// webcam can confirm our 90°-CW mapping produces a right-way-up image.
//
// Layout (all in landscape, 0,0 = physical top-left):
//   - dark background
//   - "TOP" label hugging the top edge, centered
//   - "DJINN" large and centered
//   - corner squares: TL red, TR green, BL blue, BR white (match the fbtest key)
//
// Build: CGO_ENABLED=0 GOOS=linux GOARCH=arm GOARM=7 go build -o djinn-orient ./cmd/orient
package main

import (
	"flag"
	"fmt"
	"os"
	"time"

	"djinn/deck/fb"
)

func main() {
	hold := flag.Int("hold", 25, "seconds to hold the frame")
	flag.Parse()

	b, err := fb.Open()
	if err != nil {
		fmt.Fprintln(os.Stderr, "fb open:", err)
		os.Exit(1)
	}
	defer b.Close()
	fmt.Printf("landscape canvas %dx%d\n", b.W, b.H)

	bg := fb.RGB(18, 20, 28)
	b.Clear(bg)

	// corner squares (same color key as fbtest, now placed in landscape space)
	const s = 90
	b.FillRect(0, 0, s, s, fb.RGB(220, 30, 30))         // TL red
	b.FillRect(b.W-s, 0, s, s, fb.RGB(30, 200, 60))     // TR green
	b.FillRect(0, b.H-s, s, s, fb.RGB(40, 90, 230))     // BL blue
	b.FillRect(b.W-s, b.H-s, s, s, fb.RGB(240, 240, 240)) // BR white

	// "TOP" hugging the top edge, centered
	topScale := 6
	tw := fb.TextWidth("TOP", topScale)
	b.Text("TOP", (b.W-tw)/2, 18, topScale, fb.RGB(240, 210, 20))

	// "DJINN" large and centered
	bigScale := 16
	bw := fb.TextWidth("DJINN", bigScale)
	bh := 7 * bigScale
	b.Text("DJINN", (b.W-bw)/2, (b.H-bh)/2, bigScale, fb.RGB(240, 240, 240))
	b.Present() // fb is double-buffered — blit the finished frame

	fmt.Printf("drawn; holding %ds\n", *hold)
	time.Sleep(time.Duration(*hold) * time.Second)
	fmt.Println("done")
}
