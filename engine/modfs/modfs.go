// Package modfs layers several fs.FS together so a game can read its embedded
// assets with an optional mods directory stacked on top: a file present in a
// higher layer shadows the same path in a lower one. Override is whole-file — a
// mod replaces a file, it does not merge into it.
//
// Deliberately stdlib-only (no ebiten): a pure-data package like i18n can layer
// a mods dir over its embedded locales without pulling the whole engine in.
package modfs

import (
	"io/fs"
	"sort"
)

// OverlayFS stacks filesystems low-to-high: later entries win. Build it as a
// literal, base first: modfs.OverlayFS{embedded, os.DirFS("mods")}.
type OverlayFS []fs.FS

// Open returns the file from the highest layer that has name.
func (o OverlayFS) Open(name string) (fs.File, error) {
	for i := len(o) - 1; i >= 0; i-- {
		if f, err := o[i].Open(name); err == nil {
			return f, nil
		}
	}

	return nil, &fs.PathError{Op: "open", Path: name, Err: fs.ErrNotExist}
}

// ReadDir unions entries across every layer; a higher layer's entry shadows a
// lower one with the same name. A layer missing the dir is skipped, not an
// error, so overlaying a mods dir that only has some of the base's folders (or
// none) works — enumeration still succeeds as long as one layer has the dir.
func (o OverlayFS) ReadDir(name string) ([]fs.DirEntry, error) {
	seen := map[string]fs.DirEntry{}
	found := false

	for _, layer := range o {
		entries, err := fs.ReadDir(layer, name)
		if err != nil {
			continue // ponytail: any layer error (missing dir, bad mod) = skip that layer
		}

		found = true

		for _, e := range entries {
			seen[e.Name()] = e
		}
	}

	if !found {
		return nil, &fs.PathError{Op: "readdir", Path: name, Err: fs.ErrNotExist}
	}

	out := make([]fs.DirEntry, 0, len(seen))
	for _, e := range seen {
		out = append(out, e)
	}

	sort.Slice(out, func(i, j int) bool { return out[i].Name() < out[j].Name() })

	return out, nil
}
