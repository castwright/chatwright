package viewers

import (
	"context"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"sync"
	"time"
)

var (
	apiKeyRE     = regexp.MustCompile(`"INNERTUBE_API_KEY"\s*:\s*"([^"]+)"`)
	cvRE         = regexp.MustCompile(`"INNERTUBE_CONTEXT_CLIENT_VERSION"\s*:\s*"([^"]+)"`)
	cvFallbackRE = regexp.MustCompile(`"clientVersion"\s*:\s*"([\d.]+)"`)
)

// Keys finds the interface key and client version the free count needs for
// a broadcast no chat reader is on, the way a reader does: from the video's
// watch page. Castwright's engine can be live on a broadcast no source in
// the list reads (an Unlisted one, #255), so nobody else has fetched that
// page. One fetch per video, kept while the video is the one being asked
// about; a page with no key isn't kept, so the next poll tries again.
type Keys struct {
	Origin  string        // "" is YouTube
	Client  *http.Client  // nil is http.DefaultClient
	Timeout time.Duration // 0 is 10 s

	mu    sync.Mutex
	video string
	key   string
	cv    string
}

// For is the key and client version for videoID, or "" for each it couldn't
// find.
func (k *Keys) For(ctx context.Context, videoID string) (apiKey, clientVersion string) {
	k.mu.Lock()
	if k.video == videoID && k.key != "" {
		defer k.mu.Unlock()
		return k.key, k.cv
	}
	k.mu.Unlock()
	apiKey, clientVersion = k.fetch(ctx, videoID)
	if apiKey != "" {
		k.mu.Lock()
		k.video, k.key, k.cv = videoID, apiKey, clientVersion
		k.mu.Unlock()
	}
	return apiKey, clientVersion
}

func (k *Keys) fetch(ctx context.Context, videoID string) (string, string) {
	origin := k.Origin
	if origin == "" {
		origin = Origin
	}
	timeout := k.Timeout
	if timeout == 0 {
		timeout = 10 * time.Second
	}
	client := k.Client
	if client == nil {
		client = http.DefaultClient
	}
	ctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, origin+"/watch?v="+url.QueryEscape(videoID), nil)
	if err != nil {
		return "", ""
	}
	req.Header.Set("user-agent", ua)
	req.Header.Set("accept-language", "en-US,en;q=0.9")
	req.Header.Set("cookie", "SOCS=CAI")
	res, err := client.Do(req)
	if err != nil {
		return "", ""
	}
	defer res.Body.Close()
	if res.StatusCode < 200 || res.StatusCode > 299 {
		return "", ""
	}
	b, err := io.ReadAll(io.LimitReader(res.Body, 8<<20))
	if err != nil {
		return "", ""
	}
	return PageInnerTube(string(b))
}

// PageInnerTube is a watch page's interface key and client version, as the
// chat reader reads them.
func PageInnerTube(html string) (apiKey, clientVersion string) {
	if m := apiKeyRE.FindStringSubmatch(html); m != nil {
		apiKey = m[1]
	}
	if m := cvRE.FindStringSubmatch(html); m != nil {
		clientVersion = m[1]
	} else if m := cvFallbackRE.FindStringSubmatch(html); m != nil {
		clientVersion = m[1]
	}
	return apiKey, clientVersion
}
