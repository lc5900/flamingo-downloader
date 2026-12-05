package main

import (
	"os"
	"path/filepath"

	"golang.org/x/sys/windows/registry"
)

func installWindows(chrome, fox message, installChrome, installFox bool) error {
	profile, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	profile = filepath.Join(profile, "Flamingo Native", "native-host")
	if installChrome {
		path := filepath.Join(profile, "chromium.json")
		if err := writeJSON(path, chrome); err != nil {
			return err
		}
		for _, prefix := range []string{`Software\Google\Chrome`, `Software\Chromium`, `Software\Microsoft\Edge`} {
			if err := registerWindows(prefix, path); err != nil {
				return err
			}
		}
	}
	if installFox {
		path := filepath.Join(profile, "firefox.json")
		if err := writeJSON(path, fox); err != nil {
			return err
		}
		return registerWindows(`Software\Mozilla`, path)
	}
	return nil
}

func registerWindows(prefix, manifest string) error {
	path := prefix + `\NativeMessagingHosts\` + hostName
	key, _, err := registry.CreateKey(registry.CURRENT_USER, path, registry.SET_VALUE)
	if err != nil {
		return err
	}
	defer key.Close()
	return key.SetStringValue("", manifest)
}
