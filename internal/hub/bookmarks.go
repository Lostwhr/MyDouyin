package hub

import (
	"sort"
	"strings"
	"time"
)

// ToggleBookmark adds or removes it from the local login-free bookmark list,
// keyed by (Source, ID). Bookmarks are never evicted by watch-history caps,
// never cleared by watch-history Clear/Forget, and remain usable while
// incognito (SetPaused) is enabled.
func (l *Log) ToggleBookmark(it Item) (saved bool) {
	if l == nil {
		return false
	}
	it.ID = strings.TrimSpace(it.ID)
	if it.ID == "" {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	key := it.Key()
	if _, exists := l.bookmarks[key]; exists {
		l.dropBookmarkLocked(key)
		return false
	}
	if hist, ok := l.watched[key]; ok {
		it = enrichBookmark(it, hist)
	}
	it.SavedAt = l.now().UTC()
	delete(l.bookmarkRemoved, key)
	l.bookmarks[key] = it
	l.scheduleLocked()
	return true
}

// SaveBookmark upserts it into the local bookmark list, preserving existing
// bookmark/watch-history metadata for any fields missing on it.
func (l *Log) SaveBookmark(it Item) {
	if l == nil {
		return
	}
	it.ID = strings.TrimSpace(it.ID)
	if it.ID == "" {
		return
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	l.saveBookmarkLocked(it)
}

func (l *Log) saveBookmarkLocked(it Item) {
	key := it.Key()
	if prev, ok := l.bookmarks[key]; ok {
		it = enrichBookmark(it, prev)
	}
	if hist, ok := l.watched[key]; ok {
		it = enrichBookmark(it, hist)
	}
	if it.SavedAt.IsZero() {
		it.SavedAt = l.now().UTC()
	}
	delete(l.bookmarkRemoved, key)
	l.bookmarks[key] = it
	l.scheduleLocked()
}

// MergeBookmarks unions incoming bookmarks into the local list, keyed by
// (Source, ID). Used by the living-room companion's history/sync so 收藏追剧
// and 本地收藏 cross devices without dropping the receiver's own bookmarks.
// For an existing key the newest SavedAt wins and missing metadata is filled
// from the local record, so a shallow sync payload never blanks a title/cover.
// It reports whether the store actually changed, so callers can refresh UIs
// only when a sync brought new or updated bookmarks.
func (l *Log) MergeBookmarks(items []Item) bool {
	return l.MergeBookmarksWithRemoved(items, nil)
}

// MergeBookmarksWithRemoved merges incoming bookmarks and unfollow tombstones
// (keyed by Item.Key, valued by removal time). A removal wins over a copy saved
// before it, and a bookmark saved after it brings the item back, so 取消收藏
// reaches every device instead of being undone by the next union sync.
func (l *Log) MergeBookmarksWithRemoved(items []Item, removed map[string]time.Time) bool {
	if l == nil || (len(items) == 0 && len(removed) == 0) {
		return false
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if l.bookmarkRemoved == nil {
		l.bookmarkRemoved = map[string]time.Time{}
	}
	changed := false
	for key, at := range removed {
		if key == "" || at.IsZero() {
			continue
		}
		if prev, ok := l.bookmarks[key]; ok {
			if bookmarkTime(prev).After(at) {
				continue // saved here after the removal
			}
			delete(l.bookmarks, key)
			for i := range l.folders {
				l.folders[i].drop(key)
			}
			changed = true
		}
		if cur, ok := l.bookmarkRemoved[key]; !ok || at.After(cur) {
			l.bookmarkRemoved[key] = at
			changed = true
		}
	}
	for _, it := range items {
		it.ID = strings.TrimSpace(it.ID)
		if it.ID == "" {
			continue
		}
		key := it.Key()
		itTime := bookmarkTime(it)
		if at, off := l.bookmarkRemoved[key]; off && !itTime.After(at) {
			continue // unfollowed later
		}
		if prev, ok := l.bookmarks[key]; ok {
			it = enrichBookmark(it, prev)
			if !prev.SavedAt.IsZero() && (it.SavedAt.IsZero() || prev.SavedAt.After(it.SavedAt)) {
				it.SavedAt = prev.SavedAt
			}
		} else {
			if hist, ok := l.watched[key]; ok {
				it = enrichBookmark(it, hist)
			}
			if it.SavedAt.IsZero() {
				it.SavedAt = l.now().UTC()
			}
		}
		if _, off := l.bookmarkRemoved[key]; off {
			delete(l.bookmarkRemoved, key)
			changed = true
		}
		if prev, ok := l.bookmarks[key]; !ok || prev != it {
			l.bookmarks[key] = it
			changed = true
		}
	}
	if changed {
		l.scheduleLocked()
	}
	return changed
}

// RemoveBookmark removes (src, id) from the local bookmark list.
func (l *Log) RemoveBookmark(src Source, id string) bool {
	if l == nil {
		return false
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	key := Item{Source: src, ID: id}.Key()
	l.mu.Lock()
	defer l.mu.Unlock()
	if _, exists := l.bookmarks[key]; !exists {
		return false
	}
	l.dropBookmarkLocked(key)
	return true
}

// recordBookmarkRemovedLocked timestamps a removal so it can travel through
// companion sync; the caller holds l.mu.
func (l *Log) recordBookmarkRemovedLocked(key string) {
	if l.bookmarkRemoved == nil {
		l.bookmarkRemoved = map[string]time.Time{}
	}
	l.bookmarkRemoved[key] = l.now().UTC()
}

// BookmarkRemovals returns the receipt of local unfollows, keyed by Item.Key,
// to hand the companion: deletions spread instead of being re-added by union.
func (l *Log) BookmarkRemovals() map[string]time.Time {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if len(l.bookmarkRemoved) == 0 {
		return nil
	}
	out := make(map[string]time.Time, len(l.bookmarkRemoved))
	for k, t := range l.bookmarkRemoved {
		out[k] = t
	}
	return out
}

// dropBookmarkLocked takes key out of the bookmarks and of every folder.
func (l *Log) dropBookmarkLocked(key string) {
	delete(l.bookmarks, key)
	for i := range l.folders {
		l.folders[i].drop(key)
	}
	l.recordBookmarkRemovedLocked(key)
	l.scheduleLocked()
}

// IsBookmarked reports whether (src, id) is currently in the local bookmark list.
func (l *Log) IsBookmarked(src Source, id string) bool {
	if l == nil {
		return false
	}
	id = strings.TrimSpace(id)
	if id == "" {
		return false
	}
	key := Item{Source: src, ID: id}.Key()
	l.mu.Lock()
	defer l.mu.Unlock()
	_, ok := l.bookmarks[key]
	return ok
}

// Bookmarks returns all local bookmarks ordered newest-first by SavedAt.
// Unlike Recent, Bookmarks is unaffected by incognito mode (SetPaused).
func (l *Log) Bookmarks() []Item {
	if l == nil {
		return nil
	}
	l.mu.Lock()
	out := make([]Item, 0, len(l.bookmarks))
	for _, it := range l.bookmarks {
		out = append(out, it)
	}
	l.mu.Unlock()
	sortBookmarksNewest(out)
	return out
}

// BookmarkCount returns the number of local bookmarks stored in the log.
func (l *Log) BookmarkCount() int {
	if l == nil {
		return 0
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	return len(l.bookmarks)
}

func enrichBookmark(it, fallback Item) Item {
	if it.Title == "" {
		it.Title = fallback.Title
	}
	if it.Author == "" {
		it.Author = fallback.Author
	}
	if it.UID == "" {
		it.UID = fallback.UID
	}
	if it.Cover == "" {
		it.Cover = fallback.Cover
	}
	if it.ContentKind == "" {
		it.ContentKind = fallback.ContentKind
	}
	if it.Episode == 0 {
		it.Episode = fallback.Episode
	}
	if it.TotalEpisodes == 0 {
		it.TotalEpisodes = fallback.TotalEpisodes
	}
	if it.Ref == 0 {
		it.Ref = fallback.Ref
	}
	if it.Duration == 0 {
		it.Duration = fallback.Duration
	}
	if it.Progress == 0 {
		it.Progress = fallback.Progress
	}
	it.Live = it.Live || fallback.Live
	if it.WatchedAt.IsZero() {
		it.WatchedAt = fallback.WatchedAt
	}
	return it
}

func bookmarkTime(it Item) time.Time {
	if !it.SavedAt.IsZero() {
		return it.SavedAt
	}
	return it.WatchedAt
}

func sortBookmarksNewest(items []Item) {
	sort.SliceStable(items, func(i, j int) bool {
		ti, tj := bookmarkTime(items[i]), bookmarkTime(items[j])
		if !ti.Equal(tj) {
			switch {
			case ti.IsZero() || tj.IsZero():
				return !ti.IsZero() && tj.IsZero()
			default:
				return ti.After(tj)
			}
		}
		return items[i].Key() < items[j].Key()
	})
}
