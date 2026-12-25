package hg

import (
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"reflect"
	"time"
)

// BackupKind marks a MyHongguo 追剧 backup file (#1110). The desktop and the
// phones write and read the same file, so a signed-out user can carry 追剧
// and watch progress between devices by hand.
const BackupKind = "mydouyin-hongguo-history"

const (
	backupVersion  = 1
	maxBackupBytes = 4 << 20
)

// ErrBadBackup is a file ImportBackup cannot read as a 追剧 backup.
var ErrBadBackup = errors.New("不是红果追剧备份")

type backupFile struct {
	Kind       string       `json:"kind"`
	Version    int          `json:"version"`
	ExportedAt time.Time    `json:"exportedAt"`
	Entries    []WatchEntry `json:"entries"`
}

// BackupResult counts what ImportBackup did with a backup's series.
type BackupResult struct {
	Added   int `json:"added"`
	Updated int `json:"updated"`
	Skipped int `json:"skipped"`
}

// ExportBackup is every followed or watched series here, newest first.
func (s *HistoryStore) ExportBackup() ([]byte, error) {
	s.mu.RLock()
	entries := make([]WatchEntry, 0, len(s.entries))
	for _, e := range s.entries {
		entries = append(entries, cloneWatchEntry(e))
	}
	s.mu.RUnlock()
	sortEntriesNewestFirst(entries)
	return json.MarshalIndent(backupFile{Kind: BackupKind, Version: backupVersion, ExportedAt: s.now(), Entries: entries}, "", "  ")
}

func parseBackup(data []byte) ([]WatchEntry, error) {
	if len(data) > maxBackupBytes {
		return nil, fmt.Errorf("%w：文件太大", ErrBadBackup)
	}
	var f backupFile
	if err := json.Unmarshal(data, &f); err != nil {
		return nil, fmt.Errorf("%w：%v", ErrBadBackup, err)
	}
	if f.Kind != BackupKind {
		return nil, ErrBadBackup
	}
	if f.Version > backupVersion {
		return nil, fmt.Errorf("%w：它来自更新的版本，请先升级", ErrBadBackup)
	}
	return f.Entries, nil
}

// ExportHistoryFile renders the store as the raw on-disk hongguo-history.json
// object. A phone hands this to the companion server and receives the merged
// one back, so MyHongguo 追剧 lists travel between devices without an account.
func (s *HistoryStore) ExportHistoryFile() ([]byte, error) {
	s.mu.RLock()
	entries := make([]WatchEntry, 0, len(s.entries))
	for _, e := range s.entries {
		entries = append(entries, cloneWatchEntry(e))
	}
	favoriteOff := maps.Clone(s.favoriteOff)
	s.mu.RUnlock()
	sortEntriesNewestFirst(entries)
	return json.Marshal(historyFile{Entries: entries, FavoriteOff: favoriteOff})
}

// ImportHistoryFile merges a raw on-disk hongguo-history.json exported by the
// companion server. It shares ImportBackup's merge semantics but accepts the
// store's own entries format instead of requiring the backup envelope.
func (s *HistoryStore) ImportHistoryFile(data []byte) (BackupResult, error) {
	if len(data) > maxBackupBytes {
		return BackupResult{}, fmt.Errorf("%w：文件太大", ErrBadBackup)
	}
	var file historyFile
	if err := json.Unmarshal(data, &file); err != nil {
		return BackupResult{}, fmt.Errorf("%w：%v", ErrBadBackup, err)
	}
	return s.importEntries(file.Entries, file.FavoriteOff)
}

// ImportBackup merges a backup into the store. 追剧 adds up and progress only
// moves forward (#1026): a series keeps whichever device got further, unless
// it was rewound here after the backup's record. A series removed from
// history here stays out unless the backup watched it since.
func (s *HistoryStore) ImportBackup(data []byte) (BackupResult, error) {
	entries, err := parseBackup(data)
	if err != nil {
		return BackupResult{}, err
	}
	return s.importEntries(entries, nil)
}

func (s *HistoryStore) importEntries(entries []WatchEntry, favoriteOff map[string]time.Time) (BackupResult, error) {
	var res BackupResult
	changed := false
	s.mu.Lock()
	if len(favoriteOff) > 0 {
		if s.favoriteOff == nil {
			s.favoriteOff = map[string]time.Time{}
		}
		for id, at := range favoriteOff {
			if id == "" || at.IsZero() {
				continue
			}
			// A follow recorded here after the unfollow keeps the series followed.
			if e, ok := s.entries[id]; ok && e.Favorited && e.FavoritedAt.After(at) {
				continue
			}
			recorded := false
			if cur, ok := s.favoriteOff[id]; !ok || at.After(cur) {
				s.favoriteOff[id] = at
				changed = true
				recorded = true
			}
			if e, ok := s.entries[id]; ok && e.Favorited {
				e.Favorited = false
				e.FavoritedAt = time.Time{}
				if !hasWatchHistory(e) {
					delete(s.entries, id)
				} else {
					s.entries[id] = e
				}
				res.Updated++
				changed = true
				recorded = false
			}
			if recorded {
				// New unfollow information is a sync change: the server must
				// announce it so the other devices pull and drop the series.
				res.Updated++
			}
		}
	}
	for _, in := range entries {
		id := in.SeriesID
		if id == "" {
			res.Skipped++
			continue
		}
		in = cloneWatchEntry(in)
		in.noteFinished() // a backup from before FinishedEpisodes
		if gone, hidden := s.hidden[id]; hidden && !in.UpdatedAt.After(gone) {
			in = WatchEntry{SeriesID: id, AlbumID: in.AlbumID, Title: in.Title, CoverURL: in.CoverURL,
				EpisodeCount: in.EpisodeCount, UpdatedAt: in.UpdatedAt, Favorited: in.Favorited, FavoritedAt: in.FavoritedAt}
			if !in.Favorited {
				res.Skipped++
				continue
			}
		}
		// An older favorite from another device must not resurrect a series
		// the user unfollowed here (or on the server) later.
		if in.Favorited {
			if at, off := s.favoriteOff[id]; off && !in.FavoritedAt.After(at) {
				in.Favorited = false
				in.FavoritedAt = time.Time{}
			}
		}
		local, ok := s.entries[id]
		if !ok {
			if !in.Favorited && !hasWatchHistory(in) {
				res.Skipped++
				continue
			}
			s.entries[id] = in
			if in.Favorited {
				if _, off := s.favoriteOff[id]; off {
					delete(s.favoriteOff, id)
				}
			}
			if hasWatchHistory(in) {
				delete(s.hidden, id)
			}
			res.Added++
			changed = true
			continue
		}
		before := cloneWatchEntry(local)
		merged := mergeBackupEntry(before, in)
		if merged.Favorited {
			if at, off := s.favoriteOff[id]; off && merged.FavoritedAt.After(at) {
				delete(s.favoriteOff, id)
				changed = true
			}
		}
		if reflect.DeepEqual(merged, before) {
			res.Skipped++
			continue
		}
		s.entries[id] = merged
		res.Updated++
		changed = true
	}
	if changed {
		s.pruneLocked()
		s.dirty = true
	}
	s.mu.Unlock()
	if !changed {
		return res, nil
	}
	return res, s.flushOnce()
}

// mergeBackupEntry is local with in's 追剧, its progress where in is further
// ahead, and the episodes either played through.
func mergeBackupEntry(local, in WatchEntry) WatchEntry {
	out := cloneWatchEntry(local)
	imp := cloneWatchEntry(in)
	if in.Favorited && !out.Favorited {
		out.Favorited, out.FavoritedAt = true, in.FavoritedAt
	} else if in.Favorited && out.Favorited && in.FavoritedAt.After(out.FavoritedAt) {
		out.FavoritedAt = in.FavoritedAt
	}
	if out.AlbumID == "" {
		out.AlbumID = in.AlbumID
	}
	if out.Title == "" {
		out.Title = in.Title
	}
	if out.CoverURL == "" {
		out.CoverURL = in.CoverURL
	}
	if out.EpisodeCount == 0 {
		out.EpisodeCount = in.EpisodeCount
	}
	if !hasWatchHistory(imp) {
		return out
	}
	explicit := func(e WatchEntry) bool { return e.Done != nil || e.Watched != nil }
	if hasWatchHistory(out) && explicit(out) != explicit(imp) {
		// One lists the episodes played through and the other only implies
		// them: spell them out on both so the marks add up.
		out.recordLocally()
		imp.recordLocally()
	}
	takeProgress := !hasWatchHistory(local) ||
		Ahead(imp.EpisodeIndex, imp.Position, out.EpisodeIndex, out.Position) &&
			!out.replays(imp.EpisodeIndex, imp.Position, imp.Duration, imp.UpdatedAt) &&
			(out.RewoundAt.IsZero() || imp.UpdatedAt.After(out.RewoundAt))
	if takeProgress {
		out.EpisodeID, out.EpisodeIndex = imp.EpisodeID, imp.EpisodeIndex
		out.Duration, out.Position, out.Finished = imp.Duration, imp.Position, imp.Finished
		if imp.UpdatedAt.After(out.UpdatedAt) {
			out.UpdatedAt = imp.UpdatedAt
		}
		if len(imp.Positions) > 0 {
			if out.Positions == nil {
				out.Positions = map[string]time.Duration{}
			}
			maps.Copy(out.Positions, imp.Positions)
		}
	}
	out.WatchedThrough = max(out.WatchedThrough, imp.WatchedThrough)
	out.Done = unionMarks(out.Done, imp.Done)
	out.Watched = unionMarks(out.Watched, imp.Watched)
	out.FinishedEpisodes = max(out.FinishedEpisodes, imp.FinishedEpisodes)
	out.noteFinished()
	return out
}

func unionMarks(a, b map[int]bool) map[int]bool {
	if b == nil {
		return a
	}
	if a == nil {
		return maps.Clone(b)
	}
	for k, v := range b {
		if v {
			a[k] = true
		}
	}
	return a
}
