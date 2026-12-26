package main

import (
	"context"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"time"
)

const (
	leaseFor     = 10 * time.Second
	collectEvery = 24 * time.Hour // and objects younger than this are kept
)

// lockFile opens path and locks it until it is closed.
func lockFile(path string) (*os.File, error) {
	f, err := os.OpenFile(path, os.O_CREATE|os.O_RDWR, 0o600)
	if err != nil {
		return nil, err
	}
	if err := syscall.Flock(int(f.Fd()), syscall.LOCK_EX); err != nil {
		f.Close()
		return nil, err
	}
	return f, nil
}

// lease makes one of several geckos the one that records name. It is kept by
// asking again, and passes on when its holder quits or stops asking.
func lease(name string, pid int) bool {
	dir, err := cacheDir("lease")
	if err != nil || os.MkdirAll(dir, 0o700) != nil {
		return true // recording twice beats not at all
	}
	f, err := lockFile(filepath.Join(dir, shortHash(name)))
	if err != nil {
		return true
	}
	defer f.Close()
	b, _ := io.ReadAll(f)
	holder, since, _ := strings.Cut(string(b), " ")
	other, _ := strconv.Atoi(holder)
	at, _ := strconv.ParseInt(since, 10, 64)
	if other != 0 && other != pid && time.Since(time.Unix(0, at)) < leaseFor && syscall.Kill(other, 0) == nil {
		return false
	}
	if f.Truncate(0) == nil {
		_, _ = f.WriteAt([]byte(fmt.Sprintf("%d %d", pid, time.Now().UnixNano())), 0)
	}
	return true
}

// collect drops the snapshot objects that no turn refers to any more, once a
// day. Private indexes go with them, as they may name what was dropped: the
// next snapshot starts over and writes back whatever it needs.
func (s store) collect() {
	marker := filepath.Join(s.dir, "collected")
	if st, err := os.Stat(marker); err == nil && time.Since(st.ModTime()) < collectEvery {
		return
	}
	if os.WriteFile(marker, nil, 0o600) != nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.Background(), gitFor)
	defer cancel()
	used, seen := map[string]bool{}, map[string]bool{}
	for _, t := range s.Turns() {
		for _, tree := range []string{t.Start, t.End, t.Last} {
			if tree == "" || seen[tree] {
				continue
			}
			seen[tree], used[tree] = true, true
			out, err := gitContext(ctx, s.root, s.env(), "ls-tree", "-r", "-t", "-z", tree)
			if ctx.Err() != nil {
				return
			}
			if err != nil {
				continue // already broken, nothing of it to keep
			}
			for _, entry := range strings.Split(string(out), "\x00") {
				meta, _, _ := strings.Cut(entry, "\t")
				if f := strings.Fields(meta); len(f) == 3 {
					used[f[2]] = true
				}
			}
		}
	}
	objects, _ := filepath.Glob(filepath.Join(s.dir, "objects", "??", "*"))
	dropped := false
	for _, f := range objects {
		st, err := os.Stat(f)
		if err != nil || time.Since(st.ModTime()) < collectEvery || used[filepath.Base(filepath.Dir(f))+filepath.Base(f)] {
			continue
		}
		dropped = os.Remove(f) == nil || dropped
	}
	if dropped {
		indexes, _ := filepath.Glob(filepath.Join(s.dir, "index-*"))
		for _, f := range indexes {
			os.Remove(f)
		}
	}
}
