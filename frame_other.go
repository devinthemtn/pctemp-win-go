//go:build !windows

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// trimFrame only matters on Windows, where captioned windows have a minimum height.
func trimFrame(*application.WebviewWindow) {}
