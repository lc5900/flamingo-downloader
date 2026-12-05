# Browser Native Messaging host

Flamingo's desktop package includes the Go executable
`flamingo-native-host` (`flamingo-native-host.exe` on Windows).

1. In Flamingo, open **Preferences → Integrations** and export `native-host.json`.
2. Run the installed host with the exported file. For Chrome, Chromium or Edge, pass the extension ID shown on the browser's extensions page.

```sh
flamingo-native-host configure --config /path/to/native-host.json --chromium-id <extension-id>
```

The host also registers Firefox using the extension's default ID. Specify
`--firefox-id ''` to register only Chromium, or omit `--chromium-id` for
Firefox only. On Windows, run the executable with its full path from
PowerShell. On macOS, it is inside `Flamingo Native.app/Contents/Resources/`.
On Linux, it is next to the application binary.

3. Enable **Use native messaging** in the browser extension and select the
host `com.lc5900.flamingo.bridge`. Keep the installed executable at its
registered path.

After rotating the bridge token, export the config again and rerun the
registration. The host forwards requests to the configured loopback bridge
(default port `17789`).
