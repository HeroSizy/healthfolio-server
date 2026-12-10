package desktop

import "github.com/herosizy/healthsync-server/internal/explain"

// explain is an error as the window shows it: the common ones (port taken, folder not
// writable, database busy, disk full) in plain words with a next step, in the window's
// language; anything else as it is.
func (a *App) explain(err error) string {
	if err == nil {
		return ""
	}
	return explain.Explain(a.zh, err.Error())
}

// explainText is explain for an error that arrived as text.
func (a *App) explainText(msg string) string { return explain.Explain(a.zh, msg) }

// explainShort is an error in a few words, for the status under the sidebar.
func (a *App) explainShort(msg string) string { return explain.Short(a.zh, msg) }
