package youtube

import (
	"testing"

	"github.com/castwright/chatwright/internal/app"
	"github.com/castwright/chatwright/internal/hub"
)

// A scraped message carries its InnerTube ID for channel actions (#109).
// The author's channel ID is already the author key, so the Ref leaves it
// to the index.
func TestScrapedMessagesCarryRefs(t *testing.T) {
	var refs []hub.Ref
	r := &Reader{H: app.Handlers{Message: func(f []app.Field) {
		for _, x := range f {
			if ref, ok := x.Value.(hub.Ref); ok {
				refs = append(refs, ref)
			}
		}
	}}}
	r.defaults()
	v, err := parse([]byte(`[{"addChatItemAction":{"item":{"liveChatTextMessageRenderer":{"id":"ChwKGkNJ","authorExternalChannelId":"UCa","authorName":{"simpleText":"A"},"message":{"runs":[{"text":"hi"}]}}}}}]`))
	if err != nil {
		t.Fatal(err)
	}
	r.handleActions(list(v))
	if len(refs) != 1 || refs[0] != (hub.Ref{NativeID: "ChwKGkNJ"}) {
		t.Errorf("refs = %+v", refs)
	}
}
