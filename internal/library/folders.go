package library

import (
	"context"
	"log"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"github.com/fsnotify/fsnotify"
)

// FolderNode is one folder in the library tree.
type FolderNode struct {
	Name     string
	Path     string // slash path from the library root; "" for the root
	Direct   int    // images directly inside
	Count    int    // images inside, including subfolders
	Children []*FolderNode
	Dup      bool // another folder elsewhere has the same name
}

func buildFolders(memes map[string]*Meme) *FolderNode {
	root := &FolderNode{Name: "All"}
	nodes := map[string]*FolderNode{"": root}
	var get func(p string) *FolderNode
	get = func(p string) *FolderNode {
		if n, ok := nodes[p]; ok {
			return n
		}
		parent := ""
		name := p
		if i := strings.LastIndex(p, "/"); i >= 0 {
			parent, name = p[:i], p[i+1:]
		}
		n := &FolderNode{Name: name, Path: p}
		pn := get(parent)
		pn.Children = append(pn.Children, n)
		nodes[p] = n
		return n
	}
	for _, m := range memes {
		seen := map[string]bool{}
		for _, f := range m.Files {
			folder := f.Folder()
			if seen[folder] {
				continue
			}
			seen[folder] = true
			n := get(folder)
			n.Direct++
			for p := folder; ; {
				nodes[p].Count++
				if p == "" {
					break
				}
				if i := strings.LastIndex(p, "/"); i >= 0 {
					p = p[:i]
				} else {
					p = ""
				}
			}
		}
	}
	// Mark names that occur in more than one place.
	names := map[string]int{}
	for p, n := range nodes {
		if p != "" {
			names[strings.ToLower(n.Name)]++
		}
	}
	var sortRec func(n *FolderNode)
	sortRec = func(n *FolderNode) {
		n.Dup = n.Path != "" && names[strings.ToLower(n.Name)] > 1
		sort.Slice(n.Children, func(i, j int) bool {
			a, b := n.Children[i], n.Children[j]
			sa, sb := strings.HasPrefix(a.Name, "_"), strings.HasPrefix(b.Name, "_")
			if sa != sb {
				return !sa // system folders last
			}
			return strings.ToLower(a.Name) < strings.ToLower(b.Name)
		})
		for _, c := range n.Children {
			sortRec(c)
		}
	}
	sortRec(root)
	return root
}

// FlatFolders lists every folder path, for pickers.
func (n *FolderNode) Flat() []*FolderNode {
	var out []*FolderNode
	var walk func(x *FolderNode)
	walk = func(x *FolderNode) {
		if x.Path != "" {
			out = append(out, x)
		}
		for _, c := range x.Children {
			walk(c)
		}
	}
	walk(n)
	return out
}

// Watch rescans when files under the library change (debounced), and every
// interval as a safety net for network shares and container mounts where
// file events are unreliable.
func (l *Library) Watch(ctx context.Context, interval time.Duration, onReload func()) {
	w, err := fsnotify.NewWatcher()
	if err != nil {
		log.Printf("file watcher unavailable (%v); relying on periodic rescans", err)
	}
	addAll := func() {
		if w == nil {
			return
		}
		_ = filepath.WalkDir(l.Cfg.LibraryDir(), func(p string, d os.DirEntry, err error) error {
			if err == nil && d.IsDir() {
				if strings.HasPrefix(d.Name(), ".") && p != l.Cfg.LibraryDir() {
					return filepath.SkipDir
				}
				_ = w.Add(p)
			}
			return nil
		})
	}
	addAll()
	var events <-chan fsnotify.Event
	var errs <-chan error
	if w != nil {
		defer w.Close()
		events, errs = w.Events, w.Errors
	}
	tick := time.NewTicker(interval)
	defer tick.Stop()
	var debounce <-chan time.Time
	reload := func() {
		if err := l.Reload(); err != nil {
			log.Printf("rescan: %v", err)
			return
		}
		addAll()
		if onReload != nil {
			onReload()
		}
	}
	for {
		select {
		case <-ctx.Done():
			return
		case ev := <-events:
			if strings.HasPrefix(filepath.Base(ev.Name), ".") {
				continue // our own temp files
			}
			debounce = time.After(700 * time.Millisecond)
		case err := <-errs:
			log.Printf("watcher: %v", err)
		case <-debounce:
			debounce = nil
			reload()
		case <-tick.C:
			reload()
		}
	}
}
