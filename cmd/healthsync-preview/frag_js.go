package main

import (
	"sync"
	"syscall/js"

	"github.com/egoist/mygo/ui"
)

func fragment() string { return js.Global().Get("location").Get("hash").String() }

// shotPath and shoot are for the desktop: a browser takes its own pictures.
func shotPath() string { return "" }

func shoot(string, func(*ui.Context), *sync.Mutex, bool) error { return nil }
