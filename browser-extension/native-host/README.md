# Browser Native Messaging host

Download the optional `flamingo-native-host-<platform>` archive from the
[Flamingo release](https://github.com/lc5900/flamingo-downloader/releases)
or the `flamingo-mygo-native-host-<platform>` Actions artifact. Extract it
to a stable folder. The executable is `flamingo-native-host`
(`flamingo-native-host.exe` on Windows).

1. In Flamingo, open **Preferences → Integrations** and export `native-host.json`.
2. Run the installed host with the exported file. For Chrome, Chromium or Edge, pass the extension ID shown on the browser's extensions page.

```sh
flamingo-native-host configure --config /path/to/native-host.json --chromium-id <extension-id>
```

The host also registers Firefox using the extension's default ID. Specify
`--firefox-id=` to register only Chromium, or omit `--chromium-id` for
Firefox only. Run the executable from the folder where you extracted it.

3. Enable **Use native messaging** in the browser extension and select the
host `com.lc5900.flamingo.bridge`. Keep the installed executable at its
registered path.

If a previous version registered a host from inside the desktop installation,
rerun registration from the new location or switch off **Use native messaging**
to use the local HTTP bridge. After rotating the token, export the config
again and rerun registration. Both modes use the app's loopback bridge
(default port `17789`).
