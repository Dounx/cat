//go:build darwin

package main

/*
#cgo LDFLAGS: -framework Cocoa
void setAppActivationPolicy(int regular);
*/
import "C"

import "github.com/wailsapp/wails/v3/pkg/application"

func setWindowActivationPolicy(visible bool) {
	regular := 0
	if visible {
		regular = 1
	}
	application.InvokeSync(func() {
		C.setAppActivationPolicy(C.int(regular))
	})
}
