package app

import (
	"errors"
	"fmt"
	"os"
	"path/filepath"

	mygo "github.com/egoist/mygo"
	"github.com/egoist/mygo/ui"

	"douyin/internal/hg"
)

var hgBackupFilters = []mygo.FileFilter{{Name: "红果追剧备份", Extensions: []string{"json"}}}

// hgBackupButtons are 追剧's 导出追剧 and 导入追剧 (#1110): without an
// account, 追剧 and watch progress go to and from the phones by file.
func (a *app) hgBackupButtons(c *ui.Context, h *hgApp) {
	if h.hist == nil {
		return
	}
	if ui.Button(c.Key("hg-backup-export"), tl("导出追剧")).Clicked() {
		a.hgExportBackupDialog(h)
	}
	if ui.Button(c.Key("hg-backup-import"), tl("导入追剧")).Clicked() {
		a.hgImportBackupDialog(h)
	}
}

func (a *app) hgExportBackupDialog(h *hgApp) {
	data, err := h.hist.ExportBackup()
	if err != nil {
		a.toast = "导出失败：" + err.Error()
		return
	}
	win := a.win
	now := a.clockNow()
	go func() {
		dest, err := mygo.Dialog.Save(mygo.SaveDialogOptions{
			Parent:      win,
			Title:       tl("导出追剧"),
			DefaultPath: "MyHongguo-track-" + now.Format("20060102-1504") + ".json",
			Filters:     hgBackupFilters,
		})
		if err == nil && dest != "" {
			err = os.WriteFile(dest, data, 0o644)
		}
		a.post(func() {
			switch {
			case err != nil:
				a.toast = "导出失败：" + err.Error()
			case dest != "":
				a.toast = "已导出红果追剧备份"
			}
		})
	}()
}

func (a *app) hgImportBackupDialog(h *hgApp) {
	win := a.win
	go func() {
		paths, err := mygo.Dialog.Open(mygo.OpenDialogOptions{
			Parent:  win,
			Title:   tl("导入追剧"),
			Filters: hgBackupFilters,
		})
		var data []byte
		if err == nil && len(paths) > 0 {
			data, err = os.ReadFile(paths[0])
		}
		a.post(func() {
			if err != nil {
				a.toast = "导入失败：" + err.Error()
				return
			}
			if len(data) == 0 {
				return
			}
			res, ierr := h.hist.ImportBackup(data)
			if ierr != nil {
				a.toast = "导入失败：" + ierr.Error()
				return
			}
			h.trackRev++
			a.toast = fmt.Sprintf("已导入红果追剧：新增 %d 部，更新进度 %d 部", res.Added, res.Updated)
		})
	}()
}

// restoreHGHistory merges a companion's 追剧 list and progress into the
// desktop's hongguo-history.json. The caller has already closed the open
// MyHongguo mode so its Flush cannot overwrite the synced file.
func (a *app) restoreHGHistory(raw []byte) error {
	profileDir := a.companionProfileDir()
	if profileDir == "" {
		return errors.New("找不到设置文件夹")
	}
	path := filepath.Join(profileDir, "hongguo", "hongguo-history.json")
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	st, err := hg.NewHistoryStore(path)
	if err != nil {
		return err
	}
	_, err = st.ImportHistoryFile(raw)
	return err
}
