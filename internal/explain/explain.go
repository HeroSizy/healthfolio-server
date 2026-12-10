// Package explain turns the errors that reach people most often (the port is taken, the
// data folder cannot be written, the database is busy, the disk is full) into a sentence
// with a next step, in Chinese or English. It works on the error's text, because that is
// what crosses from the server to the window and to the web dashboard; an error it does
// not know comes back as it is.
package explain

import (
	"regexp"
	"strings"
)

// Kind names a problem Explain knows.
type Kind string

const (
	Unknown     Kind = ""
	PortInUse   Kind = "port_in_use"
	PortDenied  Kind = "port_denied" // a port under 1024 without the rights for it
	NotWritable Kind = "not_writable"
	DBLocked    Kind = "db_locked"
	DiskFull    Kind = "disk_full"
	DBDamaged   Kind = "db_damaged"
	Starting    Kind = "starting"
)

var (
	listenRe = regexp.MustCompile(`listen tcp[46]? [^ ]*:(\d+)`)
	// "open /path/to/file: permission denied", "mkdir C:\x: Access is denied."
	pathRe = regexp.MustCompile(`(?:open|mkdir|create|rename|remove|write|unlinkat|chmod|stat|openat) (.+?): `)
)

// Classify finds what an error's text is about, with the port or the path it names.
func Classify(msg string) (kind Kind, detail string) {
	low := strings.ToLower(msg)
	has := func(subs ...string) bool {
		for _, s := range subs {
			if strings.Contains(low, s) {
				return true
			}
		}
		return false
	}
	switch {
	case low == "starting…" || low == "starting...":
		return Starting, ""
	case has("address already in use", "only one usage of each socket address"):
		if m := listenRe.FindStringSubmatch(msg); m != nil {
			return PortInUse, m[1]
		}
		return PortInUse, ""
	case has("no space left on device", "not enough space on the disk", "database or disk is full", "sqlite_full", "disk quota exceeded"):
		return DiskFull, ""
	case has("database is locked", "sqlite_busy", "database table is locked", "sqlite_locked"):
		return DBLocked, ""
	case has("database disk image is malformed", "file is not a database", "sqlite_corrupt", "sqlite_notadb"):
		return DBDamaged, ""
	case has("permission denied", "access is denied", "read-only file system", "operation not permitted",
		"attempt to write a readonly database", "sqlite_readonly", "unable to open database file", "sqlite_cantopen"):
		if m := listenRe.FindStringSubmatch(msg); m != nil {
			return PortDenied, m[1]
		}
		if m := pathRe.FindStringSubmatch(msg); m != nil && looksLikePath(m[1]) {
			return NotWritable, m[1]
		}
		return NotWritable, ""
	}
	return Unknown, ""
}

// looksLikePath tells a path from other words after "open" ("unable to open database file").
func looksLikePath(s string) bool {
	return strings.HasPrefix(s, "/") || strings.HasPrefix(s, "~") || strings.HasPrefix(s, ".") ||
		(len(s) > 2 && s[1] == ':' && (s[2] == '\\' || s[2] == '/'))
}

// Short is msg in a few words, for a status line or a tooltip: "Port 8787 is in use".
// An error it does not know is returned unchanged.
func Short(zh bool, msg string) string {
	kind, detail := Classify(msg)
	t := func(z, e string) string {
		if zh {
			return z
		}
		return e
	}
	switch kind {
	case Starting:
		return t("正在启动…", "Starting…")
	case PortInUse:
		return strings.TrimSpace(t("端口 "+detail+" 被占用", "Port "+detail+" is in use"))
	case PortDenied:
		return t("不能使用端口 "+detail, "Port "+detail+" is not allowed")
	case NotWritable:
		return t("数据文件夹不可写", "Can't write to the data folder")
	case DBLocked:
		return t("数据库被别的程序占用", "The database is in use elsewhere")
	case DiskFull:
		return t("磁盘已满", "The disk is full")
	case DBDamaged:
		return t("数据库文件损坏", "The database file is damaged")
	}
	return msg
}

// Explain is msg in plain words with what to do next, followed by the original text in
// brackets for whoever helps with it. An error it does not know is returned unchanged.
func Explain(zh bool, msg string) string {
	kind, detail := Classify(msg)
	t := func(z, e string) string {
		if zh {
			return z
		}
		return e
	}
	var s string
	switch kind {
	case Starting:
		return t("正在启动…", "Starting…")
	case PortInUse:
		port := detail
		if port == "" {
			port = t("这个", "that")
		}
		s = t("端口 "+port+" 已经被别的程序占用了。多半是已经开着一个 Healthfolio（看看菜单栏或托盘里的心形图标），用那个就行；不是的话，在「设置 › 端口」换一个，比如 8788，然后在 iPhone 上重新配对。",
			"Port "+port+" is already used by another program. Most likely Healthfolio is already running (look for the heart in the menu bar or tray): use that one. Otherwise change it under Settings › Port, to 8788 for example, and pair the iPhone again.")
	case PortDenied:
		s = t("系统不让用端口 "+detail+"（1024 以下的端口需要管理员权限）。在「设置 › 端口」换成 8787 这样的端口。",
			"The system won't let Healthfolio use port "+detail+" (ports under 1024 need administrator rights). Change it under Settings › Port, to 8787 for example.")
	case NotWritable:
		where := t("数据文件夹", "the data folder")
		if detail != "" {
			where = detail
		}
		s = t("写不了 "+where+"：没有权限，或者那个位置是只读的。在「设置 › 数据文件夹」换一个你能写的文件夹（比如默认位置），或者修改这个文件夹的权限。Docker 里要让挂载的目录属于容器的用户（uid 1000）。",
			"Can't write to "+where+": no permission, or the place is read-only. Choose a folder you can write to under Settings › Data folder (the default one, say), or change this folder's permissions. In Docker, the mounted folder must belong to the container's user (uid 1000).")
	case DBLocked:
		s = t("数据库正被另一个程序占用。关掉打开着 health.db 的其它程序（另一个 Healthfolio、SQLite 工具、正在同步这个文件夹的网盘），过几秒再试。",
			"The database is in use by another program. Close whatever else has health.db open (another Healthfolio, a SQLite tool, a cloud drive syncing the folder) and try again in a few seconds.")
	case DiskFull:
		s = t("磁盘满了，数据写不进去。腾出一些空间，或者在「设置 › 数据文件夹」把数据搬到更大的磁盘。",
			"The disk is full, so data can't be saved. Free some space, or move the data to a bigger disk under Settings › Data folder.")
	case DBDamaged:
		s = t("数据库文件损坏了，或者这个文件不是 Healthfolio 的数据库。不要删除它：先把整个数据文件夹复制一份留底，再换一个新的数据文件夹启动，然后让 iPhone 重新同步。",
			"The database file is damaged, or is not a Healthfolio database. Don't delete it: copy the whole data folder somewhere safe first, then start with a new data folder and let the iPhone sync again.")
	default:
		return msg
	}
	return s + t("（原始信息：", " (Original message: ") + msg + t("）", ")")
}
