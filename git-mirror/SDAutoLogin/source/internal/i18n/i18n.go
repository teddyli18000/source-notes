// Package i18n holds every user-visible string and the language selection. The
// settings page is served the same table as JSON, so the tray and the page
// cannot disagree.
package i18n

import (
	"fmt"
	"sort"
	"strconv"
	"strings"
	"sync"
)

// Lang is the language of the user interface. Log lines and code comments stay
// English so pasted logs stay readable.
type Lang string

const (
	LangAuto Lang = "auto"
	LangZH   Lang = "zh"
	LangEN   Lang = "en"
)

// text holds one user-visible string in every supported language.
type text struct {
	zh string
	en string
}

// uiText holds every interface string. Placeholders use {0}, {1} and are
// substituted by both Go and JavaScript.
var uiText = map[string]text{
	"app.name": {"校园网自动登录", "Campus Auto Login"},

	"state.checking":  {"检测中", "Checking"},
	"state.online":    {"已在线", "Online"},
	"state.offline":   {"未登录", "Offline"},
	"state.loggingIn": {"正在登录", "Signing in"},
	"state.error":     {"异常", "Error"},
	"state.unknown":   {"状态未知", "State unknown"},
	// What puts a machine in this state is the portal not answering, or - with campus
	// ranges configured - this machine's address being outside them. With none the
	// first is also what a machine that is inside the campus network with a portal that
	// is down looks like, so the wording says what was measured and not what cannot be
	// known: a machine on campus with a portal that is down is not "off campus". Nothing
	// about the session can be read from there, and it is not an error either: nothing
	// is wrong with the machine.
	"state.offCampus": {"无法连到门户（可能不在校园网）", "Cannot reach the portal (may be off campus)"},
	// The situations are finer than the states above: the same state can be a machine
	// carried out of the building or a portal that is down while the machine is still
	// inside it, and the reader's next step differs. Each one carries the word the
	// status strip and the tray menu show, and the line that says what to do next; the
	// page and the tray read both from here (internal/app.Situation), so the two cannot
	// word one situation two ways.
	"sit.notConfigured": {"还没有可用的账号", "No usable account yet"},
	"sit.notConfigured.hint": {
		"到设置页添加账号（或补上密码）并保存。",
		"Add an account on the settings page, or fill in its password, and save."},
	// The portal answered and the address this machine reaches it over is outside the
	// ranges the configuration names: the ranges are what the reader looks at, and the
	// state's own word - which hedges for the portal being unreachable - would point at the
	// wrong thing. The address and not the machine: with the criterion pinned to the route
	// to the portal, a machine can hold an address inside the ranges and reach the portal
	// over another one, so this line names the one the portal is reached over.
	"sit.offCampusNotInRanges": {
		"门户能连上，但这台机器去往门户所用的地址不在校园网网段内",
		"The portal answers, but the address this machine uses to reach it is outside the campus ranges"},
	"sit.offCampusNotInRanges.hint": {
		"检查设置页「校园网网段」里写的是不是这台机器去往门户所用的地址段。",
		"Check the campus ranges on the settings page against the address this machine uses to reach the portal."},
	// The next step of every other away round: the portal did not answer, or the
	// service's own sentence says something this program does not recognise.
	"sit.offCampus.hint": {
		"已暂停登录，只做廉价预检；网络一恢复就会继续。",
		"Signing in is paused and only the cheap pre-check runs; it goes on when the network does."},
	"sit.portalTrouble": {"门户故障：连不上门户", "Portal trouble: the portal cannot be reached"},
	"sit.portalTrouble.hint": {
		"确认门户地址，以及这台机器是否在校园网内（或需要连 VPN）；下一轮会自动重试。",
		"Check the portal address and whether this machine is inside the campus network (or needs the VPN); the next round tries again on its own."},
	"sit.portalUnreadable": {
		"门户应答了，但读不出会话",
		"The portal answered, but the session could not be read"},
	"sit.portalUnreadable.hint": {
		"门户可能在维护或改版，程序会照旧重试；程序的原文见日志。",
		"The portal may be under maintenance or have changed shape; the program keeps trying, and its own line is in the log."},
	"sit.autoLoginOff.hint": {
		"已关闭「掉线后自动登录」，这一轮不会提交登录；需要时在设置页打开。",
		"Automatic login after a disconnection is off, so nothing is submitted; turn it on in the settings page when you want it."},
	// A round that failed for a reason of its own: an account the portal refused, a
	// sign-in that did not complete. It is not a fact about where this machine is.
	"sit.problem": {"这一轮没能完成", "This round did not finish"},
	"sit.problem.hint": {
		"账号被门户拒绝时按页面提示处理；其余情况下一轮会自动重试，程序的原文见日志。",
		"Handle a refusal as the page says; otherwise the next round tries again on its own. The program's own line is in the log."},

	"tray.status":          {"状态：{0}", "Status: {0}"},
	"tray.updateAvailable": {"有新版本 {0}", "Version {0} is available"},
	"tray.internetOk":      {"外网：可达", "Internet: reachable"},
	"tray.internetFail":    {"外网：不通", "Internet: unreachable"},
	"tray.clientIP":        {"客户端 IP：{0}", "Client IP: {0}"},
	"tray.lastLogin":       {"上次登录：{0}", "Last login: {0}"},
	"tray.checkNow":        {"立即检测并登录", "Check and log in now"},
	"tray.settings":        {"打开设置页…", "Open settings page..."},
	"tray.autostart":       {"开机自动运行", "Run at startup"},
	// An entry that cannot be read is said so and left unchecked, rather than
	// drawn as the switch of a setting that is off.
	"tray.autostart.unknown": {"开机自动运行（状态未知）", "Run at startup (unknown)"},
	"tray.openConfig":        {"打开配置文件", "Open config file"},
	"tray.openLog":           {"打开日志", "Open log"},
	"tray.reload":            {"重新加载配置", "Reload config"},
	"tray.exit":              {"退出", "Exit"},
	"tray.checkRequested":    {"已触发一次检测", "A check has been requested"},
	// Shown when the portal would not sign the session in again to move it onto
	// the service type its entry puts first: the session is up, so there is
	// nothing broken, but the move is left for the reader to make.
	"tray.switchRefused": {"未能切换到首选服务类型，请在设置页处理", "Could not move onto the preferred service type, see the settings"},
	// The tooltip line for a session that is up on a service type other than the first
	// one of its entry. It says the fact and not the history: the same snapshot is
	// reached by a sign-in the operator refused halfway down the list and by a reader
	// who switched the session by hand, and calling the second one a fallback would be
	// the program telling them what they did. The one place the word "fell back" is
	// earned is the notification, which is sent at the moment the session arrives.
	"tray.degraded": {"在 {0}，这个条目的首选是 {1}", "On {0}; this entry puts {1} first"},

	// The settings a click changes without the page. Each line carries the value it
	// is on, so the menu says what the program is doing and not only what a click
	// would do.
	"tray.settingsMenu":    {"快捷设置", "Quick settings"},
	"tray.interval":        {"检测间隔：{0}", "Check interval: {0}"},
	"tray.intervalSeconds": {"{0} 秒", "{0} s"},
	"tray.intervalMinutes": {"{0} 分钟", "{0} min"},
	"tray.channel":         {"更新通道：{0}", "Update channel: {0}"},
	"tray.language":        {"语言：{0}", "Language: {0}"},
	"tray.autoLogin":       {"掉线后自动登录", "Auto login when offline"},
	"tray.switchService":   {"改用首选服务类型", "Switch to preferred service"},
	// Said in the menu because the tray cannot ask for anything: systray has no text
	// input, so the password is changed on the page and the menu says where.
	"tray.settingsHint":   {"密码请在设置页修改", "Passwords are changed on the settings page"},
	"tray.accounts":       {"账号（勾选表示启用）", "Accounts (checked: in use)"},
	"tray.accountsEmpty":  {"（未配置账号）", "(no accounts)"},
	"tray.accountItem":    {"{0}（{1}）", "{0} ({1})"},
	"tray.accountUnnamed": {"未填账号", "No account name"},

	"balloon.loggedIn":        {"已自动重新登录", "Signed back in"},
	"balloon.reconnectFailed": {"自动登录失败，请检查设置", "Auto login failed, check the settings"},
	"balloon.switchRefused": {"会话在线，但未能切换到首选服务类型，请在设置页处理",
		"Signed in, but the move onto the preferred service type was refused - see the settings"},
	// A session that is up on a service type other than the first one of its entry: said
	// once, when it arrives, and naming both ends so the reader can tell which way it
	// went. {0} is the one it is on, {1} the one its entry puts first.
	"balloon.fellBack": {"已从 {1} 降级到 {0}", "Fell back from {1} onto {0}"},

	"dlg.title":           {"校园网自动登录", "Campus Auto Login"},
	"dlg.autostartFailed": {"设置开机自启失败，请查看日志。", "Could not update the startup entry, see the log."},
	"dlg.saveFailed":      {"未能保存设置，已保持原值，详见日志。", "Could not save the setting, it is unchanged - see the log."},
	// The exit button of the settings page. The page is not the program, so a
	// request it could not deliver leaves the tray running and the reader told
	// where the exit is.
	"dlg.quitFailed":       {"退出请求没有送到程序，请从托盘菜单退出。", "The exit request did not reach the program; use the tray menu to exit."},
	"dlg.settingsFailOpen": {"无法启动设置服务，请查看日志。", "Could not start the settings service, see the log."},
	"dlg.startedBody":      {"如果浏览器没有自动打开，请访问：{0}", "If the browser did not open, visit: {0}"},
	"dlg.openedInTab":      {"没有找到能开独立窗口的浏览器，设置页已在默认浏览器里以标签页打开。", "No browser that opens a window of its own was found, so the settings page is a tab in your default browser."},

	// Why a build that carries a window of its own did not get one. Three causes,
	// one row each, because each one sends the reader somewhere different: a runtime
	// that is missing and can be installed, a session that has no display at all, and
	// a window that was asked for and failed for a reason of its own.
	//
	// Every one of them is said on the console and in the log - the console is stderr,
	// which is the same line a reader of a terminal sees - because a window that did
	// not happen is otherwise something they have to explain to themselves. English
	// log lines are the rule (see the package comment); these three are the exception
	// the rule is not for, since the reader is the one being told and the fallback is
	// the page they get instead.
	//
	// WebView2 is an installation of its own on Windows, so a machine can be perfectly
	// healthy and still have no web view for this program to draw with - the cause a
	// reader can act on, and the one this line names, with the way back (see
	// platform.noteNoWebView2).
	"window.noWebView2": {
		"这台机器上没有可用的 WebView2 运行时（Windows 的网页控件），所以设置页改用浏览器打开；装上 WebView2 运行时之后，程序会重新自己画窗口。",
		"This machine has no usable WebView2 runtime, so the settings page is opened in a browser instead; install the WebView2 runtime and the program draws the window itself again."},
	// A session with neither an X nor a Wayland display: a server, a container, or a
	// program started from a terminal with no desktop behind it. The line names both
	// variables, since setting either one is what a reader would have to do, and the
	// window is not asked for at all (see platform.OwnWindowPreferred).
	//
	// The English row is the sentence the error the opener answers with carries
	// (platform.errNoDisplay): one fact, said once, so a log that shows both lines
	// shows one reason and not two. A test holds the two to each other.
	"window.noDisplay": {
		"没有可以画窗口的显示环境：DISPLAY 与 WAYLAND_DISPLAY 都没有设置",
		"there is no display to draw a window on: neither DISPLAY nor WAYLAND_DISPLAY is set"},
	// The window was asked for and did not come back: the fault of the machine's web
	// view rather than a reason to expect, so the line carries the program's own words
	// for it in {0}. A reader who clicked gets the browser either way; what this line
	// adds is which window did not open, and why.
	"window.openFailed": {
		"程序自己画的窗口没能打开：{0}；设置页改用浏览器打开",
		"the window this program draws itself could not be opened: {0}; opening the settings page in a browser instead"},
}

func init() {
	for k, v := range webText {
		uiText[k] = v
	}
}

var (
	langMu      sync.RWMutex
	langSetting = LangAuto
	langCurrent = LangEN
)

// SetLang applies a language setting; LangAuto resolves against the OS.
func SetLang(l Lang) {
	resolved := l
	switch l {
	case LangZH:
		resolved = LangZH
	case LangEN:
		resolved = LangEN
	default:
		resolved = detectSystemLang()
	}
	langMu.Lock()
	langSetting = l
	langCurrent = resolved
	langMu.Unlock()
}

func LangSetting() Lang {
	langMu.RLock()
	defer langMu.RUnlock()
	return langSetting
}

func CurrentLang() Lang {
	langMu.RLock()
	defer langMu.RUnlock()
	return langCurrent
}

// L returns the string for key in the active language, or key itself when the
// table holds no entry.
func L(key string) string {
	t, ok := uiText[key]
	if !ok {
		return key
	}
	if CurrentLang() == LangZH && t.zh != "" {
		return t.zh
	}
	if t.en != "" {
		return t.en
	}
	return key
}

// Lf substitutes {0}, {1}, ... in the string for key.
func Lf(key string, args ...any) string {
	out := L(key)
	for i, a := range args {
		out = strings.ReplaceAll(out, "{"+strconv.Itoa(i)+"}", fmt.Sprint(a))
	}
	return out
}

// Both returns one key's wording in both languages and whether the table holds
// the key at all. It reads the entry itself rather than ALL, which answers a
// language whose wording is missing with the other one: a check that asks ALL
// whether a key is translated cannot see a missing Chinese line, since the
// English text it gets back is not empty. Every "both languages are there"
// check asks this instead.
func Both(key string) (zh, en string, ok bool) {
	entry, ok := uiText[key]
	if !ok {
		return "", "", false
	}
	return entry.zh, entry.en, true
}

// MissingBoth returns, in a stable order, every key the table holds without a
// wording in one of the two languages. An empty result is the whole of what
// "every string is translated" means.
func MissingBoth() []string {
	var missing []string
	for key, entry := range uiText {
		if strings.TrimSpace(entry.zh) == "" || strings.TrimSpace(entry.en) == "" {
			missing = append(missing, key)
		}
	}
	sort.Strings(missing)
	return missing
}

// ALL returns every message in the given language, keyed by identifier. The
// settings page consumes this so both layers share one wording source.
func ALL(l Lang) map[string]string {
	pick := func(t text) string {
		if l == LangZH && t.zh != "" {
			return t.zh
		}
		return t.en
	}
	out := make(map[string]string, len(uiText))
	for k, v := range uiText {
		out[k] = pick(v)
	}
	return out
}
