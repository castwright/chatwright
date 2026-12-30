package main

// The Windows executable carries Chatwright's icon (assets/icon.ico, the
// family-style logo from assets/logos at 16 to 256 px). It comes from the
// rsrc_windows_*.syso files beside this one: go build links them into
// Windows builds and ignores them everywhere else. They hold the icon and
// nothing more (no manifest, no version info).
// After changing the icon, run go generate and commit the result. CI fails
// when the committed files don't match.

//go:generate go run github.com/tc-hib/go-winres@v0.3.3 simply --arch amd64,arm64 --manifest none --icon assets/icon.ico
