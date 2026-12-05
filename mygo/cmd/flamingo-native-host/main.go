package main

import (
	"bufio"
	"bytes"
	"encoding/binary"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"
)

const hostName = "com.lc5900.flamingo.bridge"
const messageMax = 1 << 20

type configuration struct {
	Endpoint string `json:"endpoint"`
	Token    string `json:"token"`
}

type message = map[string]any

func main() {
	if len(os.Args) > 1 && os.Args[1] == "configure" {
		if err := configure(os.Args[2:]); err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		return
	}
	cfg, err := readConfig()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
	}
	if err := serve(os.Stdin, os.Stdout, cfg); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
}

func configPath() (string, error) {
	dir, err := os.UserConfigDir()
	return filepath.Join(dir, "Flamingo Native", "native-host.json"), err
}

func readConfig() (configuration, error) {
	path, err := configPath()
	if err != nil {
		return configuration{}, err
	}
	contents, err := os.ReadFile(path)
	if err != nil && !errors.Is(err, os.ErrNotExist) {
		return configuration{}, err
	}
	config := configuration{Endpoint: "http://127.0.0.1:17789/add"}
	if len(contents) != 0 {
		if err := json.Unmarshal(contents, &config); err != nil {
			return configuration{}, err
		}
	}
	return config, nil
}

func serve(in io.Reader, out io.Writer, config configuration) error {
	writer := bufio.NewWriter(out)
	for {
		var size uint32
		if err := binary.Read(in, binary.LittleEndian, &size); err != nil {
			if errors.Is(err, io.EOF) {
				return nil
			}
			return err
		}
		if size == 0 || size > messageMax {
			return errors.New("invalid browser message length")
		}
		frame := make([]byte, size)
		if _, err := io.ReadFull(in, frame); err != nil {
			return err
		}
		var request message
		var response message
		if err := json.Unmarshal(frame, &request); err != nil {
			response = message{"ok": false, "error": "invalid browser message"}
		} else if request["action"] == "ping" {
			response = message{"ok": true, "host": hostName}
		} else {
			response = forward(config, request)
		}
		data, err := json.Marshal(response)
		if err != nil {
			return err
		}
		if err := binary.Write(writer, binary.LittleEndian, uint32(len(data))); err != nil {
			return err
		}
		if _, err := writer.Write(data); err != nil {
			return err
		}
		if err := writer.Flush(); err != nil {
			return err
		}
	}
}

func validEndpoint(value string) bool {
	endpoint, err := url.Parse(value)
	if err != nil || endpoint.Scheme != "http" || endpoint.Path != "/add" || endpoint.User != nil ||
		endpoint.Port() == "" || endpoint.Fragment != "" || endpoint.RawQuery != "" {
		return false
	}
	ip := net.ParseIP(endpoint.Hostname())
	return ip != nil && endpoint.Hostname() == "127.0.0.1"
}

func forward(config configuration, request message) message {
	fail := func(err string) message { return message{"ok": false, "error": err} }
	if !validEndpoint(config.Endpoint) || config.Token == "" {
		return fail("configure the native host with a local bridge endpoint and token")
	}
	body := message{}
	for _, field := range []string{"url", "save_dir", "referer", "user_agent", "headers"} {
		if value, ok := request[field]; ok {
			body[field] = value
		}
	}
	if source, ok := body["url"].(string); !ok || strings.TrimSpace(source) == "" {
		return fail("url is required")
	}
	data, err := json.Marshal(body)
	if err != nil {
		return fail(err.Error())
	}
	req, err := http.NewRequest(http.MethodPost, config.Endpoint, bytes.NewReader(data))
	if err != nil {
		return fail(err.Error())
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("X-Token", config.Token)
	// Browser credentials must never go through a proxy or follow redirects.
	client := &http.Client{Timeout: 25 * time.Second, Transport: &http.Transport{},
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse }}
	defer client.CloseIdleConnections()
	resp, err := client.Do(req)
	if err != nil {
		return fail(err.Error())
	}
	defer resp.Body.Close()
	var reply message
	if err := json.NewDecoder(io.LimitReader(resp.Body, messageMax/2)).Decode(&reply); err != nil {
		return fail("bridge returned " + resp.Status)
	}
	return reply
}

var chromiumID = regexp.MustCompile(`^[a-p]{32}$`)
var firefoxID = regexp.MustCompile(`^[a-zA-Z0-9@._{}-]+$`)

func configure(args []string) error {
	flags := flag.NewFlagSet("configure", flag.ContinueOnError)
	chromium := flags.String("chromium-id", "", "Chromium extension ID")
	firefox := flags.String("firefox-id", "flamingo-downloader-bridge@lc5900.github.io", "Firefox extension ID")
	importConfig := flags.String("config", "", "native-host.json exported by Flamingo")
	if err := flags.Parse(args); err != nil {
		return err
	}
	if *chromium != "" && !chromiumID.MatchString(*chromium) || *firefox != "" && !firefoxID.MatchString(*firefox) {
		return errors.New("invalid browser extension ID")
	}
	if *chromium == "" && *firefox == "" {
		return errors.New("set at least one browser extension ID")
	}
	raw, err := os.ReadFile(*importConfig)
	if err != nil {
		return fmt.Errorf("read the exported native-host config: %w", err)
	}
	var cfg configuration
	if err := json.Unmarshal(bytes.TrimPrefix(raw, []byte{0xef, 0xbb, 0xbf}), &cfg); err != nil {
		return err
	}
	if !validEndpoint(cfg.Endpoint) || cfg.Token == "" {
		return errors.New("the exported config must contain a loopback endpoint and token")
	}
	exe, err := os.Executable()
	if err != nil {
		return err
	}
	path, err := configPath()
	if err != nil {
		return err
	}
	if err := writeJSON(path, cfg); err != nil {
		return err
	}
	chrome, fox := manifest(exe, *chromium, false), manifest(exe, *firefox, true)
	if runtime.GOOS == "windows" {
		return installWindows(chrome, fox, *chromium != "", *firefox != "")
	}
	home, err := os.UserHomeDir()
	if err != nil {
		return err
	}
	config, err := os.UserConfigDir()
	if err != nil {
		return err
	}
	chromeDirs := []string{filepath.Join(config, "google-chrome"), filepath.Join(config, "chromium"), filepath.Join(config, "microsoft-edge")}
	foxDir := filepath.Join(home, ".mozilla", "native-messaging-hosts")
	if runtime.GOOS == "darwin" {
		chromeDirs = []string{filepath.Join(config, "Google", "Chrome"), filepath.Join(config, "Chromium"), filepath.Join(config, "Microsoft Edge")}
		foxDir = filepath.Join(config, "Mozilla", "NativeMessagingHosts")
	}
	if *chromium != "" {
		for _, dir := range chromeDirs {
			if err := writeJSON(filepath.Join(dir, "NativeMessagingHosts", hostName+".json"), chrome); err != nil {
				return err
			}
		}
	}
	if *firefox != "" {
		return writeJSON(filepath.Join(foxDir, hostName+".json"), fox)
	}
	return nil
}

func manifest(exe, extension string, firefox bool) message {
	data := message{"name": hostName, "description": "Flamingo Native browser bridge", "path": exe, "type": "stdio"}
	if firefox {
		data["allowed_extensions"] = []string{extension}
	} else {
		data["allowed_origins"] = []string{"chrome-extension://" + extension + "/"}
	}
	return data
}

func writeJSON(path string, value any) error {
	data, err := json.MarshalIndent(value, "", "  ")
	if err != nil {
		return err
	}
	if err := os.MkdirAll(filepath.Dir(path), 0700); err != nil {
		return err
	}
	return os.WriteFile(path, data, 0600)
}
