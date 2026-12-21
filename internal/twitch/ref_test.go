package twitch

import (
	"testing"

	"github.com/castwright/chatwright/internal/app"
	"github.com/castwright/chatwright/internal/hub"
)

// Each line carries its IDs for channel actions (#109). A Shared Chat line's
// feed ID is the source-id, but a delete goes to the room it was read in, by
// that room's own id. A USERNOTICE's id isn't a deletable chat message.
func TestLinesCarryRefs(t *testing.T) {
	var refs []hub.Ref
	r := &Reader{Channel: "examplechannel", H: app.Handlers{Message: func(f []app.Field) {
		var got hub.Ref
		for _, x := range f {
			if ref, ok := x.Value.(hub.Ref); ok {
				got = ref
			}
		}
		refs = append(refs, got)
	}}}
	r.handle("@id=own-id;source-id=src-id;room-id=111;source-room-id=222;user-id=42;login=viewer :viewer!viewer@viewer.tmi.twitch.tv PRIVMSG #examplechannel :hi")
	r.handle("@id=sub-id;msg-id=resub;room-id=111;user-id=43;login=subber;system-msg=subber\\ssubscribed :tmi.twitch.tv USERNOTICE #examplechannel :still here")
	r.handle("@id=ann-id;msg-id=announcement;room-id=111;user-id=44;login=mod :tmi.twitch.tv USERNOTICE #examplechannel :read this")
	want := []hub.Ref{
		{UserID: "42", NativeID: "own-id", RoomID: "111"},
		{UserID: "43", RoomID: "111"}, // the system line
		{UserID: "43", RoomID: "111"}, // its message
		{UserID: "44", RoomID: "111"},
	}
	if len(refs) != len(want) {
		t.Fatalf("refs = %+v", refs)
	}
	for i := range want {
		if refs[i] != want[i] {
			t.Errorf("%d: %+v, want %+v", i, refs[i], want[i])
		}
	}
}
