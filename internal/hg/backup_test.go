package hg

import (
	"errors"
	"os"
	"path/filepath"
	"testing"
	"time"
)

// #1110: a signed-out user carries 追剧 and progress between the desktop and
// a phone by file, and neither side loses the further one.
func TestBackupKeepsFurthestProgressAndAddsUpFollows(t *testing.T) {
	dir := t.TempDir()
	desktop, _ := NewHistoryStore(filepath.Join(dir, "desktop.json"))
	phone, _ := NewHistoryStore(filepath.Join(dir, "phone.json"))
	s1 := Series{ID: "s1", Title: "甲", EpisodeCount: 20}
	s2 := Series{ID: "s2", Title: "乙", EpisodeCount: 10}

	if _, err := desktop.ToggleFavorite(s1); err != nil {
		t.Fatal(err)
	}
	ep4 := Episode{ID: "e4", Index: 4, Duration: 90 * time.Second}
	_ = desktop.RecordProgress(s1, ep4, 30*time.Second)
	_ = desktop.FinishEpisode("s1", ep4)
	_ = desktop.RecordProgress(s1, Episode{ID: "e5", Index: 5, Duration: 90 * time.Second}, 30*time.Second)

	_ = phone.RecordProgress(s1, Episode{ID: "e3", Index: 3, Duration: 90 * time.Second}, 10*time.Second)
	_, _ = phone.ToggleFavorite(s2)
	_ = phone.RecordProgress(s2, Episode{ID: "f2", Index: 2, Duration: 60 * time.Second}, 20*time.Second)

	fromDesktop, err := desktop.ExportBackup()
	if err != nil {
		t.Fatal(err)
	}
	res, err := phone.ImportBackup(fromDesktop)
	if err != nil || res != (BackupResult{Updated: 1}) {
		t.Fatalf("phone import = %+v, %v; want s1 moved forward", res, err)
	}
	got, _ := phone.Get("s1")
	if got.EpisodeIndex != 5 || got.Position != 30*time.Second || !got.Favorited || !got.HasWatched("e4", 4) {
		t.Fatalf("phone s1 = ep %d at %v followed %v watched ep4 %v; want the desktop's ep 5, followed, ep 4 watched",
			got.EpisodeIndex, got.Position, got.Favorited, got.HasWatched("e4", 4))
	}

	fromPhone, _ := phone.ExportBackup()
	res, err = desktop.ImportBackup(fromPhone)
	if err != nil || res != (BackupResult{Added: 1, Skipped: 1}) {
		t.Fatalf("desktop import = %+v, %v; want s2 added, s1 already there", res, err)
	}
	if got, _ := desktop.Get("s2"); !got.Favorited || got.EpisodeIndex != 2 || got.Title != "乙" {
		t.Fatalf("desktop s2 = %+v; want the phone's 追剧 at ep 2", got)
	}
	if res, _ := desktop.ImportBackup(fromPhone); res.Added+res.Updated != 0 {
		t.Fatalf("importing the same file twice changed %+v", res)
	}

	_ = phone.Rewind(s1, Episode{ID: "e1", Index: 1, Duration: 90 * time.Second}, 0)
	t.Cleanup(func() { _ = phone.Flush() })
	if _, err := phone.ImportBackup(fromDesktop); err != nil {
		t.Fatal(err)
	}
	if got, _ := phone.Get("s1"); got.EpisodeIndex != 1 {
		t.Fatalf("a backup from before the rewind moved s1 to ep %d", got.EpisodeIndex)
	}

	reopened, _ := NewHistoryStore(filepath.Join(dir, "desktop.json"))
	if got, _ := reopened.Get("s2"); !got.Favorited {
		t.Fatal("the import was not saved to disk")
	}
	if _, err := phone.ImportBackup([]byte(`{"channels":[]}`)); !errors.Is(err, ErrBadBackup) {
		t.Fatalf("a live follows file = %v, want ErrBadBackup", err)
	}
}

// Companion sync passes the on-disk hongguo-history.json rather than a backup
// envelope; its 追剧 and progress must merge with the same rules.
func TestImportHistoryFileMergesCompanionDiskFormat(t *testing.T) {
	dir := t.TempDir()
	local, err := NewHistoryStore(filepath.Join(dir, "local.json"))
	if err != nil {
		t.Fatal(err)
	}
	remote, err := NewHistoryStore(filepath.Join(dir, "remote.json"))
	if err != nil {
		t.Fatal(err)
	}
	s1 := Series{ID: "s1", Title: "甲", EpisodeCount: 20}
	s2 := Series{ID: "s2", Title: "乙", EpisodeCount: 10}

	if _, err := local.ToggleFavorite(s1); err != nil {
		t.Fatal(err)
	}
	_ = local.RecordProgress(s1, Episode{ID: "e3", Index: 3, Duration: 90 * time.Second}, 10*time.Second)
	_, _ = remote.ToggleFavorite(s1)
	_, _ = remote.ToggleFavorite(s2)
	_ = remote.RecordProgress(s1, Episode{ID: "e5", Index: 5, Duration: 90 * time.Second}, 30*time.Second)
	if err := remote.Flush(); err != nil {
		t.Fatal(err)
	}
	raw, err := os.ReadFile(remote.path)
	if err != nil {
		t.Fatal(err)
	}
	res, err := local.ImportHistoryFile(raw)
	if err != nil || res.Added != 1 || res.Updated != 1 {
		t.Fatalf("ImportHistoryFile = %+v, %v; want 1 added and 1 updated", res, err)
	}
	if got, _ := local.Get("s1"); !got.Favorited || got.EpisodeIndex != 5 {
		t.Fatalf("s1 = %+v; want followed at ep 5", got)
	}
	if got, _ := local.Get("s2"); !got.Favorited || got.Title != "乙" {
		t.Fatalf("s2 = %+v; want the remote 追剧 entry", got)
	}
}
