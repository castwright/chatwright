package twitchsend

// A channel's own emotes, for GET /api/emotes (#241):
//
//	Get Users            any user token, no scope
//	  https://dev.twitch.tv/docs/api/reference/#get-users
//	Get Channel Emotes   any user token, no scope
//	  https://dev.twitch.tv/docs/api/reference/#get-channel-emotes
//
// No new permission: the dock's ordinary sign-in is enough, and nobody has
// to subscribe to anything. channelemotes keeps the answers.

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/castwright/chatwright/internal/channelemotes"
	"github.com/castwright/chatwright/internal/jsjson"
	"github.com/castwright/chatwright/internal/oauth"
)

var _ channelemotes.Twitch = (*Sender)(nil)

// emoteCall is one Helix GET for the emote route: nil error means a 200
// with a data list.
func (s *Sender) emoteCall(ctx context.Context, pathAndQuery string) ([]any, error) {
	if !s.Status().SignedIn {
		return nil, channelemotes.ErrSignedOut
	}
	s.mu.Lock()
	blocked := s.now() < s.blockedUntil
	s.mu.Unlock()
	if blocked {
		return nil, channelemotes.ErrRateLimited
	}
	r, err := s.helix(ctx, http.MethodGet, pathAndQuery, nil)
	if err != nil {
		if errors.Is(err, oauth.ErrSignedOut) {
			return nil, channelemotes.ErrSignedOut
		}
		return nil, err
	}
	switch r.Status {
	case 429:
		s.rateLimited(r)
		return nil, channelemotes.ErrRateLimited
	case 401:
		if err := s.session.Expire(); err != nil {
			return nil, err
		}
		return nil, channelemotes.ErrSignedOut
	}
	data, isList := get(r.JSON, "data").([]any)
	if r.Status != 200 || !isList {
		return nil, fmt.Errorf("Twitch answered HTTP %d", r.Status)
	}
	return data, nil
}

// UserIDs is Get Users for up to 100 logins: login (lowercase) → id. A
// login Twitch doesn't know is left out.
func (s *Sender) UserIDs(ctx context.Context, logins []string) (map[string]string, error) {
	if len(logins) > 100 {
		logins = logins[:100]
	}
	qs := make([]string, len(logins))
	for i, l := range logins {
		qs[i] = "login=" + oauth.EncodeURIComponent(l)
	}
	data, err := s.emoteCall(ctx, "/helix/users?"+strings.Join(qs, "&"))
	if err != nil {
		return nil, err
	}
	out := map[string]string{}
	for _, u := range data {
		if !jsjson.Truthy(u) || !truthy(u, "id") || !truthy(u, "login") {
			continue
		}
		out[strings.ToLower(jsjson.ToString(get(u, "login")))] = jsjson.ToString(get(u, "id"))
	}
	return out, nil
}

// ChannelEmotes is Get Channel Emotes: the channel's sub, follower and
// Bits emotes, each with its 2x static image.
func (s *Sender) ChannelEmotes(ctx context.Context, id string) ([]channelemotes.Emote, error) {
	data, err := s.emoteCall(ctx, "/helix/chat/emotes?broadcaster_id="+oauth.EncodeURIComponent(id))
	if err != nil {
		return nil, err
	}
	out := []channelemotes.Emote{}
	for _, e := range data {
		if !jsjson.Truthy(e) || !truthy(e, "name") {
			continue
		}
		images := get(e, "images")
		image := httpsOnly(str(images, "url_2x", str(images, "url_1x", "")))
		if image == "" {
			continue
		}
		out = append(out, channelemotes.Emote{
			Name: jsjson.ToString(get(e, "name")), Image: image,
			Type: str(e, "emote_type", ""), Tier: str(e, "tier", ""),
		})
	}
	return out, nil
}

// httpsOnly is u when it's an https URL, else "": an image another
// program shows should never be anything else.
func httpsOnly(u string) string {
	if strings.HasPrefix(u, "https://") {
		return u
	}
	return ""
}
