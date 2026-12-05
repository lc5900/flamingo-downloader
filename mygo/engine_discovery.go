package main

import (
	"context"
	"errors"
	"io"
	"mime"
	"net/http"
	"net/url"
	"path"
	"regexp"
	"slices"
	"strings"
	"sync"
	"time"

	"golang.org/x/net/html"
)

var resourceURL = regexp.MustCompile(`(?i)(?:https?|ftp)://[^[:space:]"'<>]+|magnet:\?[^[:space:]"'<>]+`)

func discoverResources(ctx context.Context, raw string, scan bool) (discovery, error) {
	result := discovery{Candidates: []candidate{}}
	seen := map[string]int{}
	add := func(raw, source string, base *url.URL) {
		raw = strings.TrimRight(strings.TrimSpace(raw), ".,);]")
		u, err := url.Parse(raw)
		if err != nil || raw == "" || len(raw) > 16384 || len(result.Candidates) >= 500 {
			return
		}
		if base != nil {
			u = base.ResolveReference(u)
		}
		if !slices.Contains([]string{"http", "https", "ftp", "magnet"}, u.Scheme) || !validSource(u.String()) {
			return
		}
		if u.Scheme != "magnet" {
			u.Fragment = ""
		}
		key := u.String()
		if index, exists := seen[key]; exists {
			result.Candidates[index].Duplicates++
			result.Duplicates++
			return
		}
		name := strings.Trim(path.Base(u.Path), "/.")
		kind, content, score := resourceKind(u)
		seen[key] = len(result.Candidates)
		result.Candidates = append(result.Candidates, candidate{
			URL: key, Final: key, Name: name, Kind: kind, Source: source, Content: content, Score: score,
		})
	}
	if !scan {
		for _, match := range resourceURL.FindAllString(raw, 1500) {
			add(match, "text", nil)
		}
		return result, nil
	}
	page, err := url.Parse(strings.TrimSpace(raw))
	if err != nil || page.Host == "" || (page.Scheme != "http" && page.Scheme != "https") || page.User != nil {
		return result, errors.New("enter an HTTP or HTTPS page URL")
	}
	client := &http.Client{Timeout: 15 * time.Second}
	request, err := http.NewRequestWithContext(ctx, http.MethodGet, page.String(), nil)
	if err != nil {
		return result, err
	}
	response, err := client.Do(request)
	if err != nil {
		return result, err
	}
	defer response.Body.Close()
	if response.StatusCode/100 != 2 {
		return result, errors.New("page fetch returned " + response.Status)
	}
	typ, _, _ := mime.ParseMediaType(response.Header.Get("Content-Type"))
	if typ != "" && typ != "text/html" && typ != "application/xhtml+xml" && typ != "text/plain" {
		add(response.Request.URL.String(), "response", nil)
		if len(result.Candidates) == 1 {
			result.Candidates[0].Content = typ
			result.Candidates[0].Length = max(0, response.ContentLength)
		}
		return result, nil
	}
	tokenizer := html.NewTokenizer(io.LimitReader(response.Body, 4<<20))
	base := response.Request.URL
	haveBase := false
parse:
	for len(result.Candidates) < 500 {
		switch tokenizer.Next() {
		case html.ErrorToken:
			break parse
		case html.StartTagToken, html.SelfClosingTagToken:
			tag := tokenizer.Token()
			for _, attr := range tag.Attr {
				if tag.Data == "base" && attr.Key == "href" {
					if target, err := base.Parse(attr.Val); err == nil && !haveBase {
						base, haveBase = target, true
					}
					continue
				}
				switch attr.Key {
				case "href", "src", "data-src", "poster":
					add(attr.Val, tag.Data, base)
				}
			}
		case html.TextToken:
			for _, match := range resourceURL.FindAllString(string(tokenizer.Text()), 100) {
				add(match, "page", nil)
			}
		}
	}
	enrichSameOrigin(ctx, response.Request.URL, result.Candidates)
	return result, nil
}

func enrichSameOrigin(ctx context.Context, origin *url.URL, candidates []candidate) {
	ctx, cancel := context.WithTimeout(ctx, 4*time.Second)
	defer cancel()
	sameSite := func(target *url.URL) bool {
		return target != nil && target.Host == origin.Host && target.Scheme == origin.Scheme && target.User == nil
	}
	client := &http.Client{CheckRedirect: func(request *http.Request, chain []*http.Request) error {
		if !sameSite(request.URL) || len(chain) >= 4 {
			return http.ErrUseLastResponse
		}
		return nil
	}}
	semaphore := make(chan struct{}, 5)
	var workers sync.WaitGroup
	for i := range candidates[:min(25, len(candidates))] {
		target, err := url.Parse(candidates[i].URL)
		if err != nil || !sameSite(target) || candidates[i].Kind == "page" {
			continue
		}
		workers.Go(func() {
			select {
			case semaphore <- struct{}{}:
				defer func() { <-semaphore }()
			case <-ctx.Done():
				return
			}
			req, err := http.NewRequestWithContext(ctx, http.MethodHead, target.String(), nil)
			if err != nil {
				return
			}
			response, err := client.Do(req)
			if err != nil {
				return
			}
			defer response.Body.Close()
			if response.StatusCode/100 == 2 {
				candidates[i].Final = response.Request.URL.String()
				if response.ContentLength > 0 {
					candidates[i].Length = response.ContentLength
				}
				if typ, _, err := mime.ParseMediaType(response.Header.Get("Content-Type")); err == nil {
					candidates[i].Content = typ
				}
			}
		})
	}
	workers.Wait()
}

func resourceKind(u *url.URL) (string, string, int) {
	if u.Scheme == "magnet" {
		return "magnet", "", 90
	}
	ext := strings.ToLower(path.Ext(u.Path))
	typ := mime.TypeByExtension(ext)
	switch ext {
	case ".m3u8":
		return "hls", "application/vnd.apple.mpegurl", 100
	case ".mpd":
		return "dash", "application/dash+xml", 100
	case ".torrent":
		return "torrent", "application/x-bittorrent", 90
	}
	kind, _, _ := strings.Cut(typ, "/")
	switch kind {
	case "audio", "video", "image":
		return kind, typ, 80
	}
	if ext == "" || ext == ".html" || ext == ".htm" {
		return "page", typ, 15
	}
	return "file", typ, 45
}
