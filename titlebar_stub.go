//go:build !linux || !cgo || gtk3 || purego

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// movePrimaryMenuToEnd is a no-op on platforms that do not use the GTK4
// primary-menu header bar.
func movePrimaryMenuToEnd(_ *application.WebviewWindow) {}
