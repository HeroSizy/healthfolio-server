//go:build !js

package main

import (
	"bytes"
	"image/png"
	"os"
	"sync"
	"time"

	"github.com/egoist/mygo/ui"
)

func fragment() string {
	if len(os.Args) > 1 {
		return os.Args[1]
	}
	return ""
}

// shotPath is the file a picture of the window is wanted in, or "".
func shotPath() string { return os.Getenv("HEALTHFOLIO_PREVIEW_SHOT") }

// shoot draws view into the PNG file path, as a window of the preview's size on a Retina
// screen would show it, without opening a window: it needs no display, and nothing shows
// on the screen of the computer it runs on. main is held while a frame is built, as the
// main thread would be.
func shoot(path string, view func(c *ui.Context), main *sync.Mutex, dark bool) error {
	main.Lock()
	t := ui.NewTesterWith(view, 1080, 720, ui.TesterOptions{Dark: dark})
	t.SetScale(2)
	main.Unlock()
	// the page loads its data off the main thread, and some of it (the page of a report)
	// only once a frame asked for it; each round also moves the opening animations on
	for i := 0; i < 8; i++ {
		time.Sleep(100 * time.Millisecond)
		main.Lock()
		t.Frame()
		t.Advance(time.Second)
		main.Unlock()
	}
	main.Lock()
	img := t.Image()
	main.Unlock()
	var b bytes.Buffer
	if err := png.Encode(&b, img); err != nil {
		return err
	}
	return os.WriteFile(path, b.Bytes(), 0o644)
}
