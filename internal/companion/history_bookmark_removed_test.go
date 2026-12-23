package companion

import (
	"context"
	"testing"
	"time"

	"douyin/internal/hub"
)

// Sync propagates a cancelled bookmark both ways and refuses to re-add it from
// a client that still holds the older copy.
func TestHistorySyncPropagatesBookmarkRemoval(t *testing.T) {
	desk, _ := hub.OpenLog("")
	_, c := startPair(t, Handlers{History: desk})
	t0 := time.Now().UTC().Add(-time.Hour).Truncate(time.Second)
	desk.SaveBookmark(hub.Item{Source: hub.Dongpian, ID: "av_local", Title: "凡人修仙传", SavedAt: t0})

	phone, _ := hub.OpenLog("")
	if _, err := c.SyncHistoryAll(context.Background(), nil, phone.Bookmarks(), phone.BookmarkRemovals(), nil); err != nil {
		t.Fatal(err)
	}
	res, err := c.SyncHistoryAll(context.Background(), nil, nil, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Bookmarks) != 1 {
		t.Fatalf("desk bookmarks = %+v, want the shared bookmark", res.Bookmarks)
	}
	if !phone.MergeBookmarksWithRemoved(res.Bookmarks, res.BookmarkRemoved) || !phone.IsBookmarked(hub.Dongpian, "av_local") {
		t.Fatal("phone did not get the bookmark")
	}

	// Phone cancels it; the desktop drops it and returns the tombstone.
	if !phone.RemoveBookmark(hub.Dongpian, "av_local") {
		t.Fatal("phone remove failed")
	}
	res, err = c.SyncHistoryAll(context.Background(), nil, phone.Bookmarks(), phone.BookmarkRemovals(), nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Bookmarks) != 0 || len(res.BookmarkRemoved) != 1 {
		t.Fatalf("sync out = %+v, want no bookmark and one tombstone", res)
	}
	if desk.IsBookmarked(hub.Dongpian, "av_local") {
		t.Fatal("desktop kept the cancelled bookmark")
	}

	// A second device still holding the old bookmark must not restore it.
	stale := []hub.Item{{Source: hub.Dongpian, ID: "av_local", Title: "凡人修仙传", SavedAt: t0}}
	res, err = c.SyncHistoryAll(context.Background(), nil, stale, nil, nil)
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Bookmarks) != 0 || desk.IsBookmarked(hub.Dongpian, "av_local") {
		t.Fatalf("stale bookmark resurrected: out=%+v desk=%+v", res.Bookmarks, desk.Bookmarks())
	}
	if len(res.BookmarkRemoved) != 1 {
		t.Fatalf("tombstone missing from sync out: %+v", res.BookmarkRemoved)
	}
}
