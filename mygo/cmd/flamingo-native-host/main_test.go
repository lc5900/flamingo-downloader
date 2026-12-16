package main

import (
	"bytes"
	"encoding/binary"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
)

func TestBrowserMessagesForwardHeadersToLocalBridge(t *testing.T) {
	checked := make(chan bool, 1)
	server := httptest.NewServer(http.HandlerFunc(func(out http.ResponseWriter, r *http.Request) {
		var data message
		err := json.NewDecoder(r.Body).Decode(&data)
		checked <- err == nil && r.Header.Get("X-Token") == "test-token" &&
			data["referer"] == "https://example.test/episode" && data["user_agent"] == "Flamingo fixture"
		_, _ = out.Write([]byte(`{"ok":true,"task_id":"fixture"}`))
	}))
	defer server.Close()
	raw := []byte(`{"url":"https://example.test/episode.mp4","referer":"https://example.test/episode","user_agent":"Flamingo fixture"}`)
	var in, out bytes.Buffer
	if err := binary.Write(&in, binary.LittleEndian, uint32(len(raw))); err != nil {
		t.Fatal(err)
	}
	in.Write(raw)
	if err := serve(&in, &out, configuration{Endpoint: server.URL + "/add", Token: "test-token"}); err != nil {
		t.Fatal(err)
	}
	if len(checked) != 1 || !<-checked {
		t.Fatal("the bridge did not receive the token, referrer and user agent")
	}
	var size uint32
	if err := binary.Read(&out, binary.LittleEndian, &size); err != nil || int(size) != out.Len() {
		t.Fatalf("invalid response frame: length %d, error %v", size, err)
	}
	var reply message
	if err := json.Unmarshal(out.Bytes(), &reply); err != nil || reply["task_id"] != "fixture" {
		t.Fatalf("unexpected bridge reply: %v, %v", reply, err)
	}
}
