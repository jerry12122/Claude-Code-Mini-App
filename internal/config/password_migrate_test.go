package config

import (
	"bytes"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
)

func TestPasswordMigrationFailureAndConflict(t *testing.T) {
	for _, tc := range []struct {
		name     string
		conflict bool
	}{{"write failure", false}, {"external content changed", true}} {
		t.Run(tc.name, func(t *testing.T) {
			dir := t.TempDir()
			path := filepath.Join(dir, "config.yaml")
			before := []byte("original synthetic credential")
			actual := before
			if tc.conflict {
				actual = []byte("external changed content")
			}
			if err := os.WriteFile(path, actual, 0600); err != nil {
				t.Fatal(err)
			}
			called := false
			err := migratePasswordFile(path, before, []byte("hashed-only candidate"), func(from, to string) error {
				called = true
				data, e := os.ReadFile(from)
				if e != nil || bytes.Contains(data, before) {
					t.Fatal("temporary file leaked credential")
				}
				return errors.New(string(before))
			})
			if err == nil || bytes.Contains([]byte(err.Error()), before) {
				t.Fatal("migration failure was hidden or leaked secret")
			}
			if tc.conflict && called {
				t.Fatal("conflict reached replacement")
			}
			after, _ := os.ReadFile(path)
			if !bytes.Equal(after, actual) {
				t.Fatal("failed migration damaged current file")
			}
			assertNoTemp(t, dir, path)
		})
	}
}

func TestPasswordMigrationConcurrentWriters(t *testing.T) {
	dir := t.TempDir()
	path := filepath.Join(dir, "config.yaml")
	before, after := []byte("old synthetic"), []byte("new hash only")
	if os.WriteFile(path, before, 0600) != nil {
		t.Fatal("fixture")
	}
	var wg sync.WaitGroup
	var mu sync.Mutex
	successes := 0
	for i := 0; i < 6; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if migratePasswordFile(path, before, after, replacePasswordFile) == nil {
				mu.Lock()
				successes++
				mu.Unlock()
			}
		}()
	}
	wg.Wait()
	got, _ := os.ReadFile(path)
	if successes != 1 || !bytes.Equal(got, after) {
		t.Fatal("concurrent migration did not commit exactly once")
	}
	assertNoTemp(t, dir, path)
}

func TestPasswordMigrationRejectsSymlink(t *testing.T) {
	dir := t.TempDir()
	target := filepath.Join(dir, "original.yaml")
	link := filepath.Join(dir, "config.yaml")
	if os.WriteFile(target, []byte("unchanged"), 0600) != nil {
		t.Fatal("fixture")
	}
	if err := os.Symlink(target, link); err != nil {
		t.Skip("OS did not permit creating this synthetic symlink")
	}
	if migratePasswordFile(link, []byte("unchanged"), []byte("hash"), replacePasswordFile) == nil {
		t.Fatal("symlink migration accepted")
	}
	got, _ := os.ReadFile(target)
	if string(got) != "unchanged" {
		t.Fatal("symlink target changed")
	}
}
