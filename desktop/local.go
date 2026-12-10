package desktop

import "github.com/herosizy/healthsync-server/model"

// Local is what only the desktop app can do, on the computer the server runs on: the web
// dashboard's host does not have it, and the views that need it leave those parts out.
type Local interface {
	// OpenAtLogin reports whether the app starts when the user logs in; SetOpenAtLogin
	// adds or removes that login item.
	OpenAtLogin() bool
	SetOpenAtLogin(on bool) error
	// AddToClaudeDesktop adds this app as an MCP server to the configuration of the Claude
	// Desktop on this computer, and says what it did.
	AddToClaudeDesktop() model.ClaudeAdd
	// DataFolders says what is in the data folder in use and in the one the settings s
	// would use, before the folder is changed.
	DataFolders(s model.Settings) model.DataFolders
	// MoveData copies the data folder in use to the one in s, checks the copy, and only
	// then saves s and restarts the server there. The old folder is left as it is; when
	// the copy fails nothing changes and the server goes on with the old folder.
	// progress gets the bytes copied so far and the total.
	MoveData(s model.Settings, progress func(done, total int64)) error
}

// local is the host's Local side, or nil in the web dashboard.
func (a *App) local() Local {
	l, _ := a.host.(Local)
	return l
}

// setLoginItem turns "start at login" on or off, off the main thread, and says how it went.
func (a *App) setLoginItem(on bool) {
	l := a.local()
	if l == nil {
		return
	}
	a.loginItem = on
	go func() {
		err := l.SetOpenAtLogin(on)
		now := l.OpenAtLogin()
		a.host.Update(func() {
			a.loginItem = now
			switch {
			case err != nil:
				a.toast = a.t("没能设置登录时启动：", "Couldn't set start at login: ") + a.explain(err)
			case on:
				a.toast = a.t("已设置：登录后 Healthfolio 会在后台自动启动", "Done: Healthfolio starts in the background when you log in")
			default:
				a.toast = a.t("已取消登录时启动", "Healthfolio no longer starts at login")
			}
		})
	}()
}
