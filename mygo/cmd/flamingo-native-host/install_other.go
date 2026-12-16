//go:build !windows

package main

import "errors"

func installWindows(message, message, bool, bool) error {
	return errors.New("Windows native messaging registration is unavailable on this platform")
}
