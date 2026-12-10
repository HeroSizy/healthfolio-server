package desktop

import (
	"fmt"

	"github.com/egoist/mygo/ui"
)

// dataFolderCard is the question the Settings page asks before the data folder changes:
// take the data along, use the data that is already in the new folder, or start empty. It
// also shows the copy while it runs. Nothing here touches the old folder.
func (a *App) dataFolderCard(c *ui.Context, pal *palette) {
	if a.dataBusy != "" {
		ui.Text(c, a.dataBusy).FontSize(12).TextColor(pal.text).Padding(10, 12).Radius(8).Background(pal.inset)
		return
	}
	f := a.dataAsk
	if f == nil {
		return
	}
	ui.Column(c).Gap(10).Padding(14, 16).Radius(12).Background(pal.warnSoft).Children(func() {
		ui.Text(c, a.t("数据文件夹要换了，现有的数据怎么办？", "The data folder is changing. What about the data you have?")).
			FontSize(14).FontWeight(650).TextColor(pal.text)
		ui.Text(c, a.t("现在：", "Now: ")+f.From).FontSize(11.5).Font("monospace").TextColor(pal.textMuted).Selectable()
		ui.Text(c, a.t("新的：", "New: ")+f.To).FontSize(11.5).Font("monospace").TextColor(pal.textMuted).Selectable()
		if f.ToData {
			ui.Text(c, a.t("新文件夹里已经有一份 Healthfolio 数据，所以不能把现有数据搬进去（不会合并，也不会覆盖）。可以改用那一份：概览会显示那里的数据，只有在那一份里配对过的 iPhone 还能同步。现有数据原样留在现在的文件夹里。",
				"The new folder already holds Healthfolio data, so the data you have can't be moved into it (nothing is merged or overwritten). You can switch to that data: the overview will show what is there, and only iPhones paired in that data keep syncing. The data you have stays untouched in the current folder.")).
				FontSize(12).TextColor(pal.text)
			ui.Row(c).Gap(8).Children(func() {
				if ui.PrimaryButton(c, a.t("改用那里的数据", "Use the data there")).Clicked() {
					a.dataAsk = nil
					a.saveNow(a.formToSave())
				}
				if ui.Button(c, a.t("取消", "Cancel")).Clicked() {
					a.dataAsk = nil
				}
			})
			return
		}
		ui.Text(c, a.t("推荐把数据搬过去：先复制到新文件夹，逐个文件核对无误后才切换；复制期间服务会暂停一会儿。原文件夹不会被改动或删除，确认没问题后可以自己删。",
			"Moving it is recommended: the data is copied to the new folder, every file is checked, and only then does Healthfolio switch. The server pauses while it copies. The old folder is not changed or deleted; remove it yourself once you are happy.")).
			FontSize(12).TextColor(pal.text)
		ui.Text(c, a.t("从空的开始：概览、同步记录和体检报告都会变空，已配对的 iPhone 要重新配对，AI 助手的令牌也要重新生成。旧数据不会丢，还在现在的文件夹里，但 Healthfolio 不再读它。",
			"Starting empty: the overview, sync history and checkup reports will be empty, paired iPhones must pair again, and assistants need new tokens. The old data is not lost, it stays in the current folder, but Healthfolio no longer reads it.")).
			FontSize(12).TextColor(pal.warn)
		ui.Row(c).Gap(8).Children(func() {
			if ui.PrimaryButton(c, a.t("把数据搬过去", "Move the data")).Clicked() {
				a.moveData()
			}
			if ui.Button(c, a.t("从空的开始", "Start empty")).TextColor(pal.danger).Clicked() {
				a.dataAsk = nil
				a.saveNow(a.formToSave())
			}
			if ui.Button(c, a.t("取消", "Cancel")).Clicked() {
				a.dataAsk = nil
			}
		})
	})
}

// DemoDataFolder shows the question as if a new data folder had been chosen and Save
// pressed (preview only).
func (a *App) DemoDataFolder() {
	a.form.DataDir, a.formDirty = "/Volumes/T7/HealthSync", true
	if l := a.local(); l != nil {
		f := l.DataFolders(a.form)
		a.dataAsk = &f
	}
}

// formatBytes is a size as people read it: 512 KB, 3.4 MB, 1.2 GB.
func formatBytes(n int64) string {
	switch {
	case n >= 1<<30:
		return fmt.Sprintf("%.1f GB", float64(n)/(1<<30))
	case n >= 1<<20:
		return fmt.Sprintf("%.1f MB", float64(n)/(1<<20))
	default:
		return fmt.Sprintf("%d KB", (n+1023)/1024)
	}
}

// moveData copies the data to the new folder and switches to it, showing how far it is.
func (a *App) moveData() {
	l := a.local()
	if l == nil {
		return
	}
	s := a.formToSave()
	a.dataAsk = nil
	a.dataBusy = a.t("正在复制数据…", "Copying the data…")
	go func() {
		shown := -1
		err := l.MoveData(s, func(done, total int64) {
			pct := 100
			if total > 0 {
				pct = int(done * 100 / total)
			}
			if pct == shown { // one update per percent, not one per megabyte
				return
			}
			shown = pct
			a.host.Update(func() {
				a.dataBusy = fmt.Sprintf(a.t("正在复制数据… %d%%（%s / %s）", "Copying the data… %d%% (%s of %s)"), pct, formatBytes(done), formatBytes(total))
				if pct == 100 {
					a.dataBusy = a.t("正在核对复制的文件…", "Checking the copied files…")
				}
			})
		})
		a.host.Update(func() {
			a.dataBusy = ""
			if err != nil {
				a.saveErr = a.t("数据没有搬成，仍在使用原来的文件夹，原数据没有变动。", "The data was not moved. Healthfolio still uses the old folder, and the data there is unchanged. ") + a.explain(err)
				return
			}
			a.formDirty, a.saveErr = false, ""
			a.toast = a.t("数据已搬到新文件夹，服务已重启", "The data is in the new folder; the server restarted")
			a.Refresh()
		})
	}()
}
