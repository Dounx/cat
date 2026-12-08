//go:build darwin

package main

/*
#cgo LDFLAGS: -framework Cocoa
int setAppActivationPolicy(int regular);
void activateApp(void);
*/
import "C"

import (
	"time"

	"github.com/wailsapp/wails/v3/pkg/application"
)

func setWindowActivationPolicy(visible bool) {
	regular := 0
	if visible {
		regular = 1
	}
	var switched bool
	application.InvokeSync(func() {
		switched = C.setAppActivationPolicy(C.int(regular)) != 0
	})
	if visible && switched {
		time.Sleep(50 * time.Millisecond)
	}
}

func activateApp() {
	application.InvokeSync(func() {
		C.activateApp()
	})
}
