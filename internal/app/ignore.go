package app

import (
	"github.com/castwright/chatwright/internal/config"
)

// IgnoreList is who's kept off the pages: the panel's Ignored chatters card.
type IgnoreList = config.Ignore

// ignorer is the part of the source store that knows who's ignored.
type ignorer interface {
	Ignored(platform, key string) bool
}

// ignored reports whether a reader's message is chat from someone on the
// ignore list. Only chat is dropped: a sub, gift, Super Chat or membership
// still shows whoever it's from.
func ignored(fields []Field, platform string, s ignorer) bool {
	var kind string
	var author any
	for _, f := range fields {
		switch f.Key {
		case "kind":
			kind, _ = f.Value.(string)
		case "author":
			author = f.Value
		}
	}
	if kind != "chat" {
		return false
	}
	key, ok := authorKey(author)
	return ok && key != "" && s.Ignored(platform, key)
}

// Ignore is the ignore list as it stands.
func (a *App) Ignore() IgnoreList { return a.Store.Ignore() }

// SetIgnore saves the ignore list and takes everyone newly on it off the
// pages, as a ban does, so adding a bot mid-stream clears what it already
// said rather than only what it says next.
func (a *App) SetIgnore(list IgnoreList) IgnoreList {
	before := a.Store.Ignore()
	saved := a.Store.SetIgnore(list)
	for _, e := range a.Store.List() {
		var keys []string
		switch e.Platform {
		case "twitch":
			keys = saved.Twitch
		case "youtube":
			keys = saved.YouTube
		}
		for _, k := range keys {
			if !before.Has(e.Platform, k) {
				a.Hub.RemoveAuthor(e.ID, k)
			}
		}
	}
	return saved
}
