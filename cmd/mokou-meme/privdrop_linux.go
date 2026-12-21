//go:build linux

package main

import (
	"fmt"
	"os"
	"path/filepath"
	"strconv"
	"syscall"
)

// dropPrivileges runs mokou-meme as PUID:PGID when the container starts it
// as root, so files it creates in your folders belong to you. It also
// applies to commands run with "docker compose exec". Outside Docker it
// does nothing.
func dropPrivileges() error {
	if os.Getuid() != 0 || os.Getenv("MOKOU_IN_DOCKER") != "1" {
		return nil
	}
	uid, err := envID("PUID")
	if err != nil {
		return err
	}
	gid, err := envID("PGID")
	if err != nil {
		return err
	}
	if uid == 0 {
		return nil // PUID=0: run as root on purpose
	}
	root := os.Getenv("MOKOU_ROOT")
	if root == "" {
		root = "/data"
	}
	library := os.Getenv("MOKOU_LIBRARY_DIR")
	if library == "" {
		library = filepath.Join(root, "library")
	} else if !filepath.IsAbs(library) {
		library = filepath.Join(root, library)
	}
	if err := os.MkdirAll(root, 0o755); err != nil {
		return err
	}
	// Docker creates missing bind-mount folders owned by root. Hand those to
	// PUID:PGID, but never touch a folder that already holds your files
	// (except the top of the data folder, and only that folder itself).
	if ownedByRoot(root) {
		_ = os.Chown(root, uid, gid)
	}
	if ownedByRoot(library) && isEmpty(library) {
		_ = os.Chown(library, uid, gid)
	}
	if err := syscall.Setgroups([]int{gid}); err != nil {
		return fmt.Errorf("setgroups: %w", err)
	}
	if err := syscall.Setgid(gid); err != nil {
		return fmt.Errorf("setgid %d: %w", gid, err)
	}
	if err := syscall.Setuid(uid); err != nil {
		return fmt.Errorf("setuid %d: %w", uid, err)
	}
	return nil
}

func envID(name string) (int, error) {
	v := os.Getenv(name)
	if v == "" {
		return 1000, nil
	}
	n, err := strconv.Atoi(v)
	if err != nil || n < 0 {
		return 0, fmt.Errorf("%s=%q must be a number such as 1000 (run 'id -u' / 'id -g' on the host)", name, v)
	}
	return n, nil
}

func ownedByRoot(p string) bool {
	fi, err := os.Stat(p)
	if err != nil {
		return false
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	return ok && st.Uid == 0
}

func isEmpty(p string) bool {
	ents, err := os.ReadDir(p)
	return err == nil && len(ents) == 0
}
