package hub

import (
	"path/filepath"
	"testing"
	"time"
)

// 取消收藏 spreads as a tombstone: a stale bookmark copy from another device
// cannot bring it back, while saving it again after the removal does.
func TestBookmarkRemovalTombstoneSpreadsAndBlocksStale(t *testing.T) {
	dir := t.TempDir()
	a, err := OpenLog(filepath.Join(dir, "a.json"))
	if err != nil {
		t.Fatal(err)
	}
	b, err := OpenLog(filepath.Join(dir, "b.json"))
	if err != nil {
		t.Fatal(err)
	}
	t0 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return t0 }
	b.now = func() time.Time { return t0 }
	item := Item{Source: Dongpian, ID: "av_local", Title: "凡人修仙传"}
	a.SaveBookmark(item)
	if !b.MergeBookmarksWithRemoved(a.Bookmarks(), nil) || !b.IsBookmarked(Dongpian, "av_local") {
		t.Fatal("b did not receive a's bookmark")
	}

	t1 := t0.Add(time.Hour)
	b.now = func() time.Time { return t1 }
	if !b.RemoveBookmark(Dongpian, "av_local") {
		t.Fatal("b remove failed")
	}
	removed := b.BookmarkRemovals()
	if len(removed) != 1 {
		t.Fatalf("removed = %+v, want one tombstone", removed)
	}
	if !a.MergeBookmarksWithRemoved(nil, removed) || a.BookmarkCount() != 0 {
		t.Fatalf("tombstone did not remove a's bookmark: %+v", a.Bookmarks())
	}

	// A stale copy saved before the removal (t0) must not resurrect it.
	stale := []Item{{Source: Dongpian, ID: "av_local", Title: "凡人修仙传", SavedAt: t0}}
	if b.MergeBookmarksWithRemoved(stale, nil) {
		t.Fatal("stale bookmark changed b")
	}
	if b.BookmarkCount() != 0 {
		t.Fatalf("stale bookmark resurrected on b: %+v", b.Bookmarks())
	}

	// The tombstone survives a restart so an offline device's stale copy stays out.
	if err := b.Flush(); err != nil {
		t.Fatal(err)
	}
	reloaded, err := OpenLog(filepath.Join(dir, "b.json"))
	if err != nil {
		t.Fatal(err)
	}
	if reloaded.MergeBookmarksWithRemoved(stale, nil) || reloaded.BookmarkCount() != 0 {
		t.Fatalf("tombstone lost across restart: %+v", reloaded.Bookmarks())
	}

	// Saving it again after the removal wins and clears the tombstone.
	t2 := t1.Add(time.Hour)
	a.now = func() time.Time { return t2 }
	a.SaveBookmark(item)
	if !b.MergeBookmarksWithRemoved(a.Bookmarks(), a.BookmarkRemovals()) || b.BookmarkCount() != 1 {
		t.Fatalf("newer bookmark did not restore on b: %+v", b.Bookmarks())
	}
	if len(b.BookmarkRemovals()) != 0 {
		t.Fatalf("tombstone left after re-save: %+v", b.BookmarkRemovals())
	}

	if err := b.Flush(); err != nil {
		t.Fatal(err)
	}
	final, err := OpenLog(filepath.Join(dir, "b.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !final.IsBookmarked(Dongpian, "av_local") {
		t.Fatal("re-added bookmark did not persist")
	}
}
