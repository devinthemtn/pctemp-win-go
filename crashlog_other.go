//go:build !linux

package main

// logToFile is only needed on Linux (see crashlog_linux.go).
func logToFile() {}
