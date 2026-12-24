package twitchsend

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"regexp"

	"github.com/castwright/chatwright/internal/emotes"
	"github.com/castwright/chatwright/internal/jsjson"
	"github.com/castwright/chatwright/internal/oauth"
)

var emoteID = regexp.MustCompile(`^\w+$`)

// ChannelEmotes is Get Channel Emotes: a channel's sub, follower and Bits
// emotes. Any user token, no scope, and no subscription to the channel.
//
//	https://dev.twitch.tv/docs/api/reference/chat#get-channel-emotes
func (s *Sender) ChannelEmotes(ctx context.Context, broadcasterID string) ([]emotes.Emote, error) {
	if !s.Status().SignedIn {
		return nil, emotes.ErrSignedOut
	}
	s.mu.Lock()
	blocked := s.now() < s.blockedUntil
	s.mu.Unlock()
	if blocked {
		return nil, errors.New("rate limited")
	}
	r, err := s.helix(ctx, http.MethodGet, "/helix/chat/emotes?broadcaster_id="+oauth.EncodeURIComponent(broadcasterID), nil)
	if errors.Is(err, oauth.ErrSignedOut) {
		return nil, emotes.ErrSignedOut
	}
	if err != nil {
		return nil, err
	}
	switch r.Status {
	case http.StatusTooManyRequests:
		s.rateLimited(r)
		return nil, errors.New("rate limited")
	case http.StatusUnauthorized:
		return nil, errors.Join(emotes.ErrSignedOut, s.session.Expire())
	}
	data, isList := get(r.JSON, "data").([]any)
	if r.Status != http.StatusOK || !isList {
		return nil, fmt.Errorf("Twitch answered HTTP %d", r.Status)
	}
	var out []emotes.Emote
	for _, d := range data {
		if !jsjson.Truthy(d) {
			continue
		}
		id := str(d, "id", "")
		if !emoteID.MatchString(id) {
			continue
		}
		// The address chat's emotes have, at the largest size. "default" is the
		// animated one when there is one.
		out = append(out, emotes.Emote{Name: str(d, "name", ""), URL: "https://static-cdn.jtvnw.net/emoticons/v2/" + id + "/default/dark/3.0"})
	}
	return out, nil
}
