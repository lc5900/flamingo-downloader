# Privacy Notes

- The browser bridge and Local API bind to `127.0.0.1`. Requests require the bridge token, and Local API operations also require their configured scope.
- The browser Native Messaging host forwards requests to the configured loopback endpoint. It does not follow redirects or send browser data through a proxy.
- Tasks, settings, and operation logs remain in the local profile. Task exports omit request headers and per-transfer credentials. Signed URLs can still appear as task sources.
- A debug export omits process stderr and includes engine paths, runtime status and aggregate task counts. Review it before sharing.
- Flamingo supports media remuxing through FFmpeg for accessible streams. DRM-protected streams are outside the supported formats.
