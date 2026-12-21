// Package themes finds the overlay's and dock's themes (#171): the presets
// built into Chatwright and the user's own in the app folder's themes/.
//
// A theme is a CSS file loaded after the page's own style, so it can change
// the page's variables or add rules of its own. Each page kind has its own
// folder: themes/overlay/<name>.css and themes/dock/<name>.css. A user's file
// with a preset's name replaces that preset. "default" is the built-in look,
// no file at all, and is always there.
package themes

import (
	"errors"
	"io/fs"
	"os"
	"path"
	"path/filepath"
	"regexp"
	"sort"
	"strings"

	"github.com/castwright/chatwright/internal/config"
)

// nameRE is what a theme's name may look like: a file name without the
// extension, no path, nothing hidden.
var nameRE = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9 _.-]{0,63}$`)

// ValidKind reports whether kind is a page that takes a theme.
func ValidKind(kind string) bool {
	for _, k := range config.ThemeKinds {
		if k == kind {
			return true
		}
	}
	return false
}

// ValidName reports whether name could be a theme: it says nothing about
// whether one exists.
func ValidName(name string) bool {
	return nameRE.MatchString(name) && !strings.Contains(name, "..")
}

// Choice is one theme in a list.
type Choice struct {
	Name   string `json:"name"`
	Custom bool   `json:"custom"` // from the user's folder (it may replace a preset)
}

// Catalog is where themes come from.
type Catalog struct {
	Builtin fs.FS  // the presets: <kind>/<name>.css; nil → none
	Dir     string // the user's themes/ folder; "" → none
}

// List is kind's themes: "default" first, then the rest by name.
func (c Catalog) List(kind string) []Choice {
	out := []Choice{{Name: config.DefaultTheme}}
	if !ValidKind(kind) {
		return out
	}
	seen := map[string]int{}
	add := func(name string, custom bool) {
		if !ValidName(name) || name == config.DefaultTheme {
			return
		}
		if i, ok := seen[name]; ok {
			out[i].Custom = out[i].Custom || custom
			return
		}
		seen[name] = len(out)
		out = append(out, Choice{Name: name, Custom: custom})
	}
	if c.Builtin != nil {
		if entries, err := fs.ReadDir(c.Builtin, kind); err == nil {
			for _, e := range entries {
				if n, ok := cssName(e.Name()); ok && !e.IsDir() {
					add(n, false)
				}
			}
		}
	}
	if c.Dir != "" {
		if entries, err := os.ReadDir(filepath.Join(c.Dir, kind)); err == nil {
			for _, e := range entries {
				if n, ok := cssName(e.Name()); ok && !e.IsDir() {
					add(n, true)
				}
			}
		}
	}
	rest := out[1:]
	sort.Slice(rest, func(i, j int) bool { return strings.ToLower(rest[i].Name) < strings.ToLower(rest[j].Name) })
	return out
}

// Has reports whether kind has a theme called name ("default" always).
func (c Catalog) Has(kind, name string) bool {
	if !ValidKind(kind) {
		return false
	}
	if name == config.DefaultTheme {
		return true
	}
	_, ok := c.Read(kind, name)
	return ok
}

// Read is the CSS of kind's theme name: the user's file if there is one, else
// the preset. "default" is empty. False means there's no such theme.
func (c Catalog) Read(kind, name string) ([]byte, bool) {
	if !ValidKind(kind) || !ValidName(name) {
		return nil, false
	}
	if name == config.DefaultTheme {
		return []byte{}, true
	}
	if c.Dir != "" {
		if b, err := os.ReadFile(filepath.Join(c.Dir, kind, name+".css")); err == nil {
			return b, true
		}
	}
	if c.Builtin != nil {
		if b, err := fs.ReadFile(c.Builtin, path.Join(kind, name+".css")); err == nil {
			return b, true
		}
	}
	return nil, false
}

// MaxSize is the most a saved theme may hold. A theme is a page of
// variables and a few rules; this is room for far more than that.
const MaxSize = 64 << 10

// Why Save turns a theme down.
var (
	ErrNoFolder = errors.New("no themes folder to save into")
	ErrName     = errors.New("not a theme name: letters, digits, spaces, '-', '_' and '.', up to 64, and not \"default\"")
	ErrPreset   = errors.New("that's a built-in preset's name: save it under a name of your own")
	ErrTaken    = errors.New("a theme with that name in other capitals is already in the folder")
	ErrTooBig   = errors.New("theme too large")
)

// Save writes kind's theme name into the user's folder (#172), replacing a
// file of the same name. It won't take "default", a preset's name (unless
// the user's folder already has a file that replaces that preset), or a
// name that differs from a file already there only in capitals: on macOS
// and Windows those are the same file.
func (c Catalog) Save(kind, name string, css []byte) error {
	if c.Dir == "" {
		return ErrNoFolder
	}
	if !ValidKind(kind) || !ValidName(name) || strings.EqualFold(name, config.DefaultTheme) {
		return ErrName
	}
	if len(css) > MaxSize {
		return ErrTooBig
	}
	dir := filepath.Join(c.Dir, kind)
	if err := os.MkdirAll(dir, 0o755); err != nil {
		return err
	}
	mine := false
	if entries, err := os.ReadDir(dir); err == nil {
		for _, e := range entries {
			n, ok := cssName(e.Name())
			if !ok {
				continue
			}
			if n == name {
				mine = true
			} else if strings.EqualFold(n, name) {
				return ErrTaken
			}
		}
	}
	if !mine && c.Builtin != nil {
		if _, err := fs.Stat(c.Builtin, path.Join(kind, name+".css")); err == nil {
			return ErrPreset
		}
	}
	// A whole file or none: write beside it, then swap it in.
	tmp, err := os.CreateTemp(dir, ".save-*.tmp")
	if err != nil {
		return err
	}
	defer os.Remove(tmp.Name())
	if _, err := tmp.Write(css); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	return os.Rename(tmp.Name(), filepath.Join(dir, name+".css"))
}

// cssName is a .css file's name without the extension. Only a lower-case
// ".css" counts, so the list matches what Read finds on every filesystem.
func cssName(file string) (string, bool) {
	if !strings.HasSuffix(file, ".css") {
		return "", false
	}
	return strings.TrimSuffix(file, ".css"), true
}
