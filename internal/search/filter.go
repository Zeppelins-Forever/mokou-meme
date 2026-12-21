package search

import (
	"strconv"
	"strings"
)

// filter returns which docs pass the query's filters.
func (ix *Index) filter(q Query, opt Options) []bool {
	out := make([]bool, len(ix.docs))
	wantTrash := opt.ShowTrash
	for _, f := range q.Filters {
		if !f.Negate && ((f.Key == "in" && strings.HasPrefix(strings.ToLower(strings.TrimLeft(f.Value, "/")), "_trash")) || (f.Key == "is" && f.Value == "trash")) {
			wantTrash = true
		}
	}
	for i, d := range ix.docs {
		if d.Trashed && !wantTrash {
			continue
		}
		ok := true
		for _, f := range q.Filters {
			if match(d, f) == f.Negate {
				ok = false
				break
			}
		}
		out[i] = ok
	}
	return out
}

// FolderMatches reports whether a folder path matches an in: filter value.
// A value with a slash matches that folder and everything below it. A bare
// name matches any folder with that name at any depth, so two "funny"
// folders in different places are both found by in:funny but told apart by
// in:work/funny.
func FolderMatches(folder, value string) bool {
	folder = strings.ToLower(folder)
	v := strings.ToLower(strings.Trim(value, "/"))
	if v == "" {
		return folder == ""
	}
	if strings.HasPrefix(value, "/") || strings.Contains(v, "/") {
		return folder == v || strings.HasPrefix(folder, v+"/")
	}
	for _, seg := range strings.Split(folder, "/") {
		if seg == v {
			return true
		}
	}
	return false
}

func match(d *Doc, f Filter) bool {
	v := strings.ToLower(strings.TrimSpace(f.Value))
	switch f.Key {
	case "in":
		for _, fo := range d.Folders {
			if FolderMatches(fo, f.Value) {
				return true
			}
		}
		return false
	case "tag":
		v = strings.ReplaceAll(v, "_", " ")
		for _, t := range d.Tags {
			if t == v {
				return true
			}
		}
		return false
	case "char":
		v = strings.ReplaceAll(v, "_", " ")
		for _, c := range d.Characters {
			if strings.Contains(c, v) {
				return true
			}
		}
		return false
	case "has":
		switch v {
		case "notes", "translation":
			return d.HasNotes
		case "ai":
			return d.HasAI
		case "tags":
			return d.HasUser
		case "fav", "favorite":
			return d.Favorite
		}
		return false
	case "is":
		switch v {
		case "untagged":
			return !d.HasUser && !d.HasAI
		case "fav", "favorite":
			return d.Favorite
		case "sensitive", "nsfw":
			return IsSensitive(d.Rating)
		case "safe", "sfw":
			return !IsSensitive(d.Rating)
		case "trash":
			return d.Trashed
		case "inbox":
			for _, fo := range d.Folders {
				if FolderMatches(fo, "/_inbox") {
					return true
				}
			}
			return false
		case "used":
			return d.Uses > 0
		}
		return false
	case "rating":
		for _, r := range strings.Split(v, ",") {
			if len(r) > 0 && d.Rating != "" && d.Rating[0] == r[0] {
				return true
			}
		}
		return false
	case "ext":
		return strings.TrimPrefix(d.Ext, ".") == strings.TrimPrefix(v, ".")
	case "name":
		return strings.Contains(d.Name, v)
	case "pool":
		n, _ := strconv.Atoi(v)
		for _, p := range d.Pools {
			if p == n {
				return true
			}
		}
		return false
	case "post":
		n, _ := strconv.Atoi(v)
		return n != 0 && d.PostID == n
	}
	return true
}

// IsSensitive is true for any Danbooru rating other than general.
func IsSensitive(rating string) bool {
	return rating != "" && rating != "g"
}
