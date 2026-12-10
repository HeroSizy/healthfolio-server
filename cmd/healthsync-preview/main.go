// Healthsync-preview runs the desktop app's window with sample data, in a browser
// (GOOS=js GOARCH=wasm) or on the desktop. It is for screenshots and design work.
//
//	go run github.com/egoist/mygo/cmd/mygo dev -web ./cmd/healthsync-preview
//
// URL fragments pick a page and a language: #history, #pair, #mcp, #settings, #en. More:
// #pair-trouble (a phone that cannot get through), #mcp-code-key (an assistant, and a
// token just made), #welcome (the first-launch steps), #item (the overview with the trend
// of a checkup item open), #lin and #mum (another person's data), #empty (no phone paired,
// no data).
//
// On the desktop the fragment is the first argument, and HEALTHFOLIO_PREVIEW_SHOT=file.png
// draws the window into that file without opening one (#dark for the dark look):
//
//	HEALTHFOLIO_PREVIEW_SHOT=overview.png go run ./cmd/healthsync-preview '#en-dark'
package main

import (
	"log"
	"strings"
	"sync"
	"time"

	"github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"
	"github.com/herosizy/healthsync-server/desktop"
)

func main() {
	var win *mygo.Window
	// drawn stands in for the main thread when the window is only drawn into a picture
	var drawn sync.Mutex
	update := func(fn func()) {
		switch {
		case shotPath() != "":
			drawn.Lock()
			fn()
			drawn.Unlock()
		case win == nil:
			fn()
		default:
			win.Update(fn)
		}
	}
	s := desktop.NewSample(update)
	frag := fragment()
	// #pair-trouble: the pairing page as when the phone cannot get through
	s.PairTrouble = strings.Contains(frag, "trouble")
	s.Empty = strings.Contains(frag, "empty")
	app := desktop.New(s, !strings.Contains(frag, "en"))
	setup := func() {
		for _, p := range []string{"lin", "mum"} {
			if strings.Contains(frag, p) {
				app.DemoPerson(p)
			}
		}
		if strings.Contains(frag, "item") {
			app.DemoTrend()
		}
		if strings.Contains(frag, "demo") {
			// a sync arrives after 3 s, and on #pair-demo a phone pairs after 6 s
			go func() {
				time.Sleep(3 * time.Second)
				update(func() { s.SimulateSync(280) })
				app.Refresh()
				if strings.Contains(frag, "pair") {
					time.Sleep(3 * time.Second)
					update(func() { s.SimulatePair("Zen 的 iPhone") })
					app.Refresh()
				}
			}()
		}
		if strings.Contains(frag, "welcome") {
			app.ShowOnboarding()
			return
		}
		for _, p := range []string{"history", "pair", "mcp", "reports", "settings"} {
			if strings.Contains(frag, p) {
				app.ShowPage(p)
				if p == "pair" {
					if s.PairTrouble {
						app.DemoPairHelp()
					}
					_, _ = s.NewPairCode()
				}
				if p == "settings" && strings.Contains(frag, "move") {
					app.DemoDataFolder() // #settings-move: the data folder question
				}
				if p == "mcp" {
					// #mcp-code, #mcp-cursor, #mcp-vscode, #mcp-other pick the assistant
					// (Claude Desktop without one); "key" shows a token just made
					client := "claude_desktop"
					for key, id := range map[string]string{"code": "claude_code", "cursor": "cursor", "vscode": "vscode", "other": "other"} {
						if strings.Contains(frag, key) {
							client = id
						}
					}
					app.DemoMCP(client, strings.Contains(frag, "key") || strings.Contains(frag, "token"))
				}
				return
			}
		}
		app.Refresh()
	}
	if path := shotPath(); path != "" {
		drawn.Lock()
		setup()
		drawn.Unlock()
		if err := shoot(path, app.View, &drawn, strings.Contains(frag, "dark")); err != nil {
			log.Fatal(err)
		}
		return
	}
	mygo.App.WhenReady(func() {
		win = mygo.NewWindow(mygo.WindowOptions{Title: "Healthfolio", Width: 1080, Height: 720, Content: ui.View(app.View)})
		setup()
	})
	if err := mygo.App.Run(); err != nil {
		log.Fatal(err)
	}
}
