package hg

import (
	"path/filepath"
	"testing"
	"time"
)

// 取消追剧 travels through the companion's hongguo-history file as a
// favoriteOff tombstone: it clears another device's older follow, survives a
// stale favorite coming back, and loses to a newer follow.
func TestFavoriteOffTravelsAndBeatsStaleFavorite(t *testing.T) {
	dir := t.TempDir()
	a, _ := NewHistoryStore(filepath.Join(dir, "a.json"))
	b, _ := NewHistoryStore(filepath.Join(dir, "b.json"))
	series := Series{ID: "s1", Title: "甲", EpisodeCount: 20}
	t0 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	a.now = func() time.Time { return t0 }
	if _, err := a.ToggleFavorite(series); err != nil {
		t.Fatal(err)
	}
	followed, err := a.ExportHistoryFile()
	if err != nil {
		t.Fatal(err)
	}
	if res, err := b.ImportHistoryFile(followed); err != nil || res.Added != 1 {
		t.Fatalf("import favorite = %+v, %v", res, err)
	}
	if !b.IsFavorited("s1") {
		t.Fatal("b did not get the follow")
	}

	// b unfollows later; its tombstone reaches a and removes the follow there.
	t1 := t0.Add(time.Hour)
	b.now = func() time.Time { return t1 }
	if on, err := b.ToggleFavorite(series); err != nil || on {
		t.Fatalf("b unfollow = %v, %v", on, err)
	}
	unfollowed, err := b.ExportHistoryFile()
	if err != nil {
		t.Fatal(err)
	}
	if res, err := a.ImportHistoryFile(unfollowed); err != nil || res.Updated != 1 {
		t.Fatalf("import unfollow = %+v, %v", res, err)
	}
	if a.IsFavorited("s1") {
		t.Fatal("unfollow did not clear a's favorite")
	}
	if at, ok := a.FavoriteOffAt("s1"); !ok || !at.Equal(t1) {
		t.Fatalf("a favoriteOff = %v, %v; want %v", at, ok, t1)
	}

	// a's old export must not bring the favorite back on b.
	if res, err := b.ImportHistoryFile(followed); err != nil || res.Added+res.Updated != 0 {
		t.Fatalf("stale import = %+v, %v; want no change", res, err)
	}
	if b.IsFavorited("s1") {
		t.Fatal("a stale favorite resurrected the series on b")
	}

	// Following again after the tombstone wins everywhere.
	t2 := t1.Add(time.Hour)
	a.now = func() time.Time { return t2 }
	if on, err := a.ToggleFavorite(series); err != nil || !on {
		t.Fatalf("a re-follow = %v, %v", on, err)
	}
	refollowed, _ := a.ExportHistoryFile()
	if res, err := b.ImportHistoryFile(refollowed); err != nil || res.Added+res.Updated == 0 {
		t.Fatalf("import re-follow = %+v, %v", res, err)
	}
	if !b.IsFavorited("s1") {
		t.Fatal("newer follow did not restore the series on b")
	}
	if _, ok := b.FavoriteOffAt("s1"); ok {
		t.Fatal("newer follow left a tombstone behind on b")
	}
}

// Cancelling a favorite that only exists in the account still leaves a local
// tombstone, so a failed cloud write or an old companion copy cannot revive it.
func TestCancelCloudOnlyFavoriteLeavesTombstone(t *testing.T) {
	dir := t.TempDir()
	local, _ := NewHistoryStore(filepath.Join(dir, "local.json"))
	other, _ := NewHistoryStore(filepath.Join(dir, "other.json"))
	t0 := time.Date(2026, 12, 23, 10, 0, 0, 0, time.UTC)
	other.now = func() time.Time { return t0 }
	if _, err := other.ToggleFavorite(Series{ID: "s1", Title: "甲"}); err != nil {
		t.Fatal(err)
	}
	local.now = func() time.Time { return t0.Add(time.Hour) }
	if err := local.CancelFavorite("s1"); err != nil {
		t.Fatal(err)
	}
	if at, ok := local.FavoriteOffAt("s1"); !ok || at.IsZero() {
		t.Fatal("CancelFavorite did not record a tombstone")
	}
	if local.IsFavorited("s1") {
		t.Fatal("CancelFavorite left the series favorited")
	}
	oldFavorite, _ := other.ExportHistoryFile()
	if _, err := local.ImportHistoryFile(oldFavorite); err != nil {
		t.Fatal(err)
	}
	if local.IsFavorited("s1") {
		t.Fatal("older favorite resurrected a cloud-only cancel")
	}
}
