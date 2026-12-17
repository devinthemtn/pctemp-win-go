//go:build !linux

package main

import "github.com/wailsapp/wails/v3/pkg/application"

// These are only needed on Linux (see window_linux.go).

func clearBackground(*application.WebviewWindow) {}

func setOverride(*application.WebviewWindow, bool) {}

func startBarDrag(*application.WebviewWindow, func()) {}
