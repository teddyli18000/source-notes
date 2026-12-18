package i18n

// webText holds the wording of the settings page; init merges it into uiText, so
// the page is served from the same table as the tray.
var webText = map[string]text{
	"tab.general":  {"常规", "General"},
	"tab.advanced": {"高级", "Advanced"},
	"tab.about":    {"关于", "About"},

	"sub.accounts":     {"账号", "Accounts"},
	"sub.connectivity": {"连接检测", "Connectivity"},

	// The headings of the cards the page is laid out in, one key per group, and
	// the one line under the heading that says what the card is for. They are a
	// family of their own rather than a rename of sub.* above: the two keys the
	// page already had stay where they are, since the markup and the page tests
	// name them, and a group the page did not have takes a new key. sub.options
	// went with the card that held it - the page's options are three cards now.
	//
	// The line is one line by design - the card is read at a glance - and the
	// reason a field inside it exists stays in that field's own .why.
	"sec.status":            {"状态", "Status"},
	"sec.status.hint":       {"只读：程序读到的状况，这里没有可改的设置。", "Read-only: what the program read, with nothing to set here."},
	"sec.pacing":            {"检测节奏", "Check pacing"},
	"sec.pacing.hint":       {"多久查一次，离开校园网时怎么放慢。", "How often to check, and how the wait grows off campus."},
	"sec.behaviour":         {"行为", "Behaviour"},
	"sec.behaviour.hint":    {"掉线、开机、以及已在线上时各做什么。", "After a drop, at startup, and while a session is up."},
	"sec.updates":           {"更新", "Updates"},
	"sec.updates.hint":      {"是否问发布页，跟哪个通道。", "Whether to ask the release page, and on which channel."},
	"sec.campusRanges":      {"校园网网段", "Campus network ranges"},
	"sec.campusRanges.hint": {"哪些地址算校内，用于判定离网。", "Which addresses count as on campus for the off-campus test."},
	// The two panels behind the other two tabs: their cards were headed with the
	// tab's own word, so the tab and the card under it said the same word twice on
	// one screen. Each card now says what it holds instead.
	"sec.advanced": {"门户与接口", "Portal and API"},
	"sec.about":    {"版本与路径", "Version and paths"},

	// The login list, in priority order.
	"acct.order.hint": {
		"列表顺序就是优先级，从上往下依次尝试。",
		"The list order is the priority; entries are tried from the top down."},
	"acct.card":          {"账号 {0}", "Account {0}"},
	"acct.enabled":       {"启用", "Enabled"},
	"acct.active":        {"当前使用", "In use"},
	"acct.disabled":      {"已停用", "Disabled"},
	"acct.skipped":       {"{0} 后重试 · {1}", "retrying in {0} · {1}"},
	"acct.services":      {"服务类型（按尝试顺序）", "Service types (tried in this order)"},
	"acct.services.hint": {"不选则按校园网本身登录。", "With none picked, the campus network itself is used."},
	"acct.addService":    {"添加服务类型", "Add a service type"},
	"acct.custom":        {"自定义后缀…", "Custom suffix..."},
	"acct.custom.ph":     {"例如 @zgyd", "for example @zgyd"},
	// The two controls of the service row are drawn once per account and are named
	// after the card they are on: three cards say "Add a service type" otherwise,
	// and a reader who cannot see which card the focus is in hears the same name
	// three times. The number is the card's, which is the order they are tried in.
	"acct.addServiceFor": {"账号 {0}：添加服务类型", "Add a service type to account {0}"},
	"acct.customFor":     {"账号 {0}：自定义服务后缀", "Custom service suffix for account {0}"},
	"acct.add":           {"添加账号", "Add account"},
	"acct.remove":        {"删除", "Remove"},
	"acct.up":            {"上移", "Move up"},
	"acct.down":          {"下移", "Move down"},
	"acct.drag":          {"拖动以调整优先级", "Drag to change the priority"},
	"acct.test":          {"测试", "Test"},
	"acct.testing":       {"测试中…", "Testing..."},
	"acct.test.dirty":    {"保存后才能测试", "Save first, then test"},
	"acct.testOk":        {"登录成功", "login accepted"},
	"acct.testOnline":    {"当前已在线，未提交登录", "already signed in, nothing submitted"},
	"acct.testFail":      {"被拒绝：{0}", "refused: {0}"},
	"acct.empty": {
		"还没有账号，请添加一个。",
		"No account yet, add one."},
	"acct.summary":     {"{0} 个账号 · 当前使用 {1}", "{0} accounts · in use: {1}"},
	"acct.summaryOnly": {"{0} 个账号", "{0} accounts"},
	"acct.allDisabled": {"所有账号都已停用，不会尝试登录。", "All accounts are disabled; nothing will be signed in."},

	// Shown on the card whose account the session is on, whenever there is
	// another service type of that entry to move it to.
	"acct.preferred.now": {
		"会话当前在 {0}，本账号的首选是 {1}。",
		"The session is on {0}; this account puts {1} first."},
	"acct.preferred.same": {
		"会话当前在 {0}，这也正是本账号的首选。",
		"The session is on {0}, this account's preferred service type."},
	// Shown when the portal would not sign in again to move a session that is up.
	// The line tells the reader what to do, since the program has stopped trying
	// and the second button is the only way out while a session is up.
	"acct.preferred.refused": {
		"需手动处理：自动切换到 {0} 被门户拒绝（{1}）。可点「重新登录」再试一次，或点「打开门户页面」注销当前会话后再试。",
		"Needs doing by hand: the move onto {0} was refused ({1}). Press \"Sign in again\" to try once more, or \"Open the portal\" to log the session out and try again."},
	"acct.preferred.choose": {"改为", "Change to"},
	"acct.preferred.btn":    {"重新登录", "Sign in again"},
	"acct.preferred.portal": {"打开门户页面", "Open the portal"},
	"acct.preferred.none": {
		"无法切换：会话已不在线，或这个服务类型不在该账号的列表里。",
		"Nothing to switch: the session is down, or that service type is not one this account lists."},
	"acct.preferred.moved": {"已用 {0} 重新登录。", "Signed in again as {0}."},
	"acct.preferred.failed": {
		"门户没有换：{0}。会话维持原样。",
		"The portal would not sign in again: {0}. The session stays as it is."},
	"acct.switch.dirty": {"保存后才能切换", "Save first, then switch"},

	// The line above the readings for a session that is up on a service type other
	// than the first one of its entry: the operator refused the first one and the
	// portal signed in with another. Both are named, since which way the session went
	// is the point. It is a line and not a dialog - the session works - and the button
	// stays on it after the program has stopped trying on its own, because asking by
	// hand is the reader's to do and is not bound by the configured attempt count.
	// Said without the history for the reason tray.degraded is: a session the reader
	// switched by hand is on a service type that is not the first one of its entry too,
	// and "fell back" would be the program telling them what they did.
	"degraded.now": {
		"会话当前在 {0}，这个条目的首选是 {1}",
		"The session is on {0}; this entry puts {1} first"},
	"degraded.givenUp": {
		"自动回搬失败 {0} 次后已放弃，可以手动重试。",
		"Automatic moves stopped after {0} refusals; use the button to try again by hand."},
	"degraded.retry": {"重试 {0}", "Retry {0}"},

	"field.account":       {"账号", "Account"},
	"field.account.hint":  {"学号、用户名或邮箱均可", "Student id, user name or mail address"},
	"field.password":      {"密码", "Password"},
	"field.password.keep": {"已设置，留空表示不改动", "Set; leave it empty to keep it"},
	// Shown on a card whose password the server reads from the password file,
	// in place of the field, which is closed there.
	"field.password.fromFile":         {"密码来自 {0}", "Read from {0}"},
	"field.password.fromFile.unnamed": {"密码来自密码文件", "Read from the password file"},
	"field.show":                      {"显示", "Show"},
	"field.hide":                      {"隐藏", "Hide"},

	"field.rememberPassword": {"记住密码（写入配置文件）", "Remember passwords (write them to the config file)"},
	// A hint is one line and its reason is folded under it: the settings column is
	// 380px wide, so a paragraph there reads as the page talking. The fold is the one
	// the status strip already puts the program's own sentence in.
	"field.rememberPassword.hint": {"关闭后密码不写进磁盘。", "With this off, no password is written to disk."},
	"field.rememberPassword.why": {
		"没有存下来的密码，掉线后没人能替读者登录：程序要等有人回到机器前。",
		"With no password stored, a disconnection cannot be signed in again while nobody is at the machine."},
	"field.passwordFile":      {"密码文件", "Password file"},
	"field.passwordFile.hint": {"留空则密码仍存在 config.json 里。", "Empty keeps the passwords in config.json."},
	"field.passwordFile.why": {
		"每行一条「账号:密码」；整份文件都没有冒号时，就是一个密码，归第一个账号。读到的密码不会再写回 config.json。",
		"One account:password per line, or a single password for the first entry if no line holds a colon. Passwords read from it are not written back to config.json."},
	"field.autoLogin": {"掉线后自动登录", "Sign in automatically after a disconnection"},
	"field.autostart": {"开机自动运行", "Run at startup"},
	// The line under the box when the entry could not be read: the box itself is
	// drawn as neither on nor off, so this is what says why.
	"field.autostart.unknown": {
		"无法读取开机自启的状态，勾选框未表示开或关。",
		"The startup setting could not be read, so the box shows neither on nor off."},
	"field.switchService": {"启动时把已在线的会话换成首选服务类型", "Move a session that is already up onto the first service type"},
	"field.switchService.hint": {
		"已在线的会话会被换到首选服务类型。",
		"A session already up is moved onto the first service type."},
	"field.switchService.why": {
		"程序启动前就已登录的会话（例如手动登录的）如果不在账号的首选服务类型上，会重新登录一次换过去；关掉则保持不变，用账号卡片上的按钮手动切换。关掉「掉线后自动登录」时也不会自动切换。",
		"A session that was up before the program started - one signed in by hand, say - is signed in again when it is not on the first service type of its account. With this off it is left as it is, and the button on its card moves it by hand; nothing is switched on its own either while automatic login is off."},
	"field.checkUpdates":      {"启动时检查新版本", "Look for a newer release"},
	"field.checkUpdates.hint": {"默认关闭；开启后每隔几小时问一次发布页。", "Off by default; the release page is asked every few hours."},
	"field.checkUpdates.why": {
		"能自己替换自己的安装会自动升级；装成系统包或容器的只提示。",
		"An install that can replace itself is updated; one that came from a package or an image is only told."},

	"field.updateChannel": {"更新通道", "Update channel"},
	"channel.stable":      {"正式版", "Stable"},
	"channel.prerelease":  {"尝鲜版（含预发布）", "Pre-release (includes them)"},
	"field.interval":      {"检测间隔（秒）", "Check interval (seconds)"},
	// Both ends of the range, since the page refuses a number outside it rather than
	// saving a repaired one: a hint that named only the minimum would leave the reader
	// with no way to look up what the refusal is about. See err.intervalTooLarge.
	"field.interval.hint": {"5 秒到 24 小时（86400 秒）", "5 seconds to 24 hours (86400 seconds)"},
	// The wait grows while the pre-check judges this machine away, which is not the same
	// claim as the machine being off the campus network: with no ranges configured that
	// judgement is the portal not answering, and a portal that is down is a portal that is
	// down. So the title says it is the judgement and the fold names both halves of it, for
	// the reason state.offCampus says what was measured too. The hint keeps the range,
	// because the refusal beside the box is about that range.
	"field.offCampusInterval": {
		"判定不在校园网时的检测间隔上限（秒）",
		"Check interval cap while judged off campus (seconds)"},
	"field.offCampusInterval.hint": {
		"5 秒到 86400 秒；判定离网时，等待逐轮拉长到此上限。",
		"5 to 86400 s; judged off campus, the wait grows to this cap."},
	"field.offCampusInterval.why": {
		"预检判定这台机器不在校园网时（没配校园网网段时，就是连不到门户；配了网段时，还要加上本机地址不在网段内），两轮之间的等待会逐轮拉长到这个上限，且不短于上面的检测间隔。每轮只做一次廉价预检：问一次门户首页是否可达，不登录、不读会话。",
		"When the pre-check judges this machine off the campus network - with no campus ranges configured that is the portal not answering, and with ranges it also needs none of this machine's addresses to be inside them - the wait between rounds grows towards this cap and is never shorter than the check interval. A round is one cheap question to the portal page, with no sign-in and no session read."},
	// The count is of the portal's refusals, not of the attempts: a sign-in that times out
	// is tried again and costs nothing of this budget, so the title says what is counted.
	"field.preferredMoveLimit": {
		"回搬被拒多少次后不再尝试（0 表示不限制）",
		"Stops trying after this many refused moves (0 = no limit)"},
	"field.preferredMoveLimit.hint": {
		"只数门户的拒绝，超时不算；0 表示不限制。",
		"Only the portal's refusals count, not timeouts; 0 = no limit."},
	"field.preferredMoveLimit.why": {
		"在同一会话里累计；回到首选服务类型、换到新会话或重启后重新计数。达到后程序不再自动尝试，页面与托盘会说明，可以手动切换。",
		"They add up within one session and start again once the session is on the preferred type, on a new session, or after a restart. After that the program stops trying on its own, says so on the page and in the tray, and leaves the move to the reader."},

	"field.checkInternet": {"同时探测外网可达性（仅用于状态提示）", "Also probe Internet reachability (status only)"},
	// The campus-network criterion: the portal being reachable, and optionally an
	// address of this machine inside one of the configured ranges.
	//
	// The list has no label key of its own: the card it sits in is headed by
	// sec.campusRanges, and a label of the same two words under that heading said
	// the group twice. The line under the list and the reason below it are what is
	// left, and they are the two things a heading cannot say.
	"field.campusCIDRs.hint": {
		"每行一个；留空则只看门户是否可达。",
		"One per line; with none, the portal being reachable decides."},
	// What the field is for, once the hint has said what is needed before typing: with no
	// ranges named the portal answering is the whole test, and a portal that answers from
	// off campus as well leaves that test with nothing to notice, which is the machine with
	// a second network card, a hotspot or a VPN in the way. Which of the two a reader has is
	// theirs to say.
	"field.campusCIDRs.why": {
		"例如 10.9.0.0/16。当门户从校外也能打开时（插了第二个网卡、开着热点、连着 VPN），才需要填上网段，让判据收紧到只看本机地址。",
		"For example 10.9.0.0/16. Fill them in when the portal answers from off campus as well - a second network card, a hotspot, a VPN - so that the test also asks whether this machine's own address is inside one of them."},
	// The two lists the script draws a row at a time. A row has no label of its own in
	// the markup - the heading above the list names the list - and a screen reader
	// reaching the second line of the third row needs to hear which line it is: the
	// name is the list's, numbered, and it is a name rather than a label because a
	// label per row would be the heading said once per line.
	"field.campusCIDRs.row": {"校园网网段 {0}", "Campus network range {0}"},
	"btn.addCidr":           {"添加网段", "Add range"},
	"field.probes":          {"连通性检测地址", "Reachability probe addresses"},
	"field.probes.row":      {"连通性检测地址 {0}", "Reachability probe address {0}"},
	"field.probes.hint":     {"任一地址正常返回，即认为外网可用", "The Internet counts as reachable when any of them answers normally"},
	"field.language":        {"界面语言", "Interface language"},
	// The language is saved on its own, which is why it can be changed on a first run
	// the rest of the form would be refused on: the line says so, and the answer to the
	// change says what is still unfixed.
	"field.language.hint": {
		"改了就生效，与别的字段分开保存。",
		"Applied at once, saved apart from the other fields."},

	// The fold that carries the reason a rule exists, under the one line of it. It is
	// the status strip's Details in the other place a reader meets the program's own
	// words.
	"field.why": {"为什么？", "Why?"},

	"lang.auto": {"跟随系统", "Follow system"},
	"lang.zh":   {"简体中文", "Chinese (simplified)"},
	"lang.en":   {"English", "English"},

	// The service types the portal's own dropdown lists. The command line and
	// the log keep their English names; the page shows them in the interface
	// language.
	"op.campus": {"校园网", "Campus network"},
	"op.zgyd":   {"中国移动", "China Mobile"},
	"op.cucc":   {"中国联通", "China Unicom"},
	"op.ctc":    {"中国电信", "China Telecom"},

	"field.portalHome":    {"门户首页地址", "Portal home URL"},
	"field.apiEndpoint":   {"认证接口地址", "Authentication API URL"},
	"field.accountPrefix": {"账号前缀", "Account prefix"},
	"field.accountPrefix.hint": {"桌面浏览器登录固定为 “,0,”。",
		"Fixed to \",0,\" for a desktop browser login."},
	"field.httpTimeout": {"请求超时（秒）", "Request timeout (seconds)"},
	"field.jsVersion":   {"jsVersion 参数", "jsVersion parameter"},
	"field.verboseLog":  {"详细日志（记录每次检测的诊断信息）", "Verbose logging (per-check diagnostics)"},
	"advanced.note":     {"除非门户地址有变动，否则无需修改。", "Nothing here needs changing unless the portal address changed."},

	"status.clientIp":   {"客户端 IP", "Client IP"},
	"status.account":    {"在线账号", "Signed in as"},
	"status.entry":      {"使用中的账号", "Account in use"},
	"status.since":      {"会话开始", "Session since"},
	"status.lastLogin":  {"上次自动登录", "Last auto login"},
	"status.internet":   {"外网", "Internet"},
	"status.checked":    {"上次检查", "Last check"},
	"status.checkedAgo": {"{0} 秒前", "{0}s ago"},
	"status.checkedMin": {"{0} 分钟前", "{0}m ago"},
	// The strip's stand-in when nothing has been read yet: seven items reading "-" is a
	// page with nothing to say, and this says which nothing it is. It is drawn only when
	// the notice line is empty, so the two never both say what is not known.
	"status.noneYet": {"还没有读到会话", "No session has been read yet"},
	// The line the service publishes before its first round has finished. It used to
	// reach the reader as the English sentence the log carries ("waiting for first
	// check"), in either language - and once the strip became a live region, it was
	// read out in English too. The sentence still travels, as the log's; the page shows
	// this wording, which the service names by key (service.MessageKeyWaitingForFirstCheck).
	"status.waitingFirstCheck": {"等待首次检测", "Waiting for the first check"},
	"status.internetOk":        {"可达", "reachable"},
	"status.internetNo":        {"不通", "unreachable"},
	"status.checkNow":          {"立即检测", "Check now"},
	// The fold under the notice line that holds the program's own sentence: the
	// interface speaks the language it was set to, and the sentence the service writes
	// does not. It is kept, folded away, because it carries the numbers and the error a
	// report needs.
	"status.detail":    {"详情（程序的原文）", "Details (the program's own words)"},
	"status.testLogin": {"测试首个账号", "Test the first account"},
	// Shown while the portal would not move the session where the order of the
	// login list says it should be. The session is up, so nothing else in the
	// strip says there is anything to do.
	"status.attention": {"需处理", "needs attention"},
	"status.switchRefused": {
		"需手动处理：会话停在 {1}，未能切换到 {0}，请用下方账号卡片上的按钮",
		"Needs doing by hand: the session stays on {1} and could not move onto {0} - use the buttons on the account card below"},

	"btn.save":       {"保存", "Save"},
	"btn.reload":     {"重新载入配置", "Reload config"},
	"btn.openConfig": {"打开配置文件", "Open config file"},
	"btn.openLog":    {"打开日志", "Open log"},
	"btn.quit":       {"退出程序", "Quit"},
	"btn.addProbe":   {"添加地址", "Add address"},
	"btn.remove":     {"删除", "Remove"},
	"btn.ok":         {"确定", "OK"},
	"btn.cancel":     {"取消", "Cancel"},

	"test.raw":     {"原始应答", "Raw reply"},
	"test.retcode": {"ret_code", "ret_code"},

	"about.version":     {"版本", "Version"},
	"about.platform":    {"运行平台", "Platform"},
	"about.repo":        {"项目主页", "Project"},
	"about.license":     {"许可", "License"},
	"about.configPath":  {"配置文件", "Config file"},
	"about.logPath":     {"日志文件", "Log file"},
	"about.logTail":     {"最近日志", "Recent log"},
	"about.update":      {"新版本", "Newer release"},
	"about.update.idle": {"尚未检查", "Not checked yet"},
	"btn.checkUpdate":   {"检查更新", "Check for updates"},
	"err.noUpdater":     {"本次运行没有发布页可问", "This run has no release page to ask"},
	"about.security": {"设置页默认只监听本机回环地址，并使用一次性令牌鉴权。",
		"The settings page listens on loopback by default and requires a one time token."},
	// The line under the exit button, which sits on the About card rather than in
	// the footer: the footer is shown only while there is something to save, so a
	// page with nothing to save had no way out at all - every exit in a --settings
	// run, where there is no tray to go back to. The line says what the button
	// costs, since a button marked Quit on a page of settings does not say it.
	"about.quit.hint": {
		"退出后不再检测；--settings 部署下这里是唯一的出口。",
		"Checks stop with it; on --settings this is the only way out."},

	"msg.saved": {"已保存，并立即重新检测了一次。", "Saved, and one check was run immediately."},
	// The language saves on its own, so its answer cannot be the page's one answer to a
	// save: the whole configuration may still be refused afterwards, and the reader is
	// told which of the two happened.
	"msg.langSaved": {"界面语言已切换。", "The interface language has changed."},
	"msg.langSavedPendingRest": {
		"语言已切换，其余字段还需修正后才能保存。",
		"The language changed; the other fields still need fixing before they can be saved."},
	// The tooltip of the save button while a field this page has judged is holding it:
	// the button is greyed, and this is what it is greyed for.
	"msg.saveBlocked": {"有字段还需要修正，先按提示改好", "Some fields need fixing first - see the lines under them"},
	"msg.reloaded":    {"已重新载入配置文件，未保存的修改已丢弃。", "Reloaded the config file; unsaved changes were discarded."},
	"msg.autostart":   {"开机自启设置已更新。", "The startup setting has been updated."},
	"msg.stale":       {"设置页已失效，请从托盘重新打开。", "This page is no longer valid, open it again from the tray."},
	// The other failure a request that did not come back can be, and the one that is
	// not a page whose session is gone: the answer was given up on at its deadline,
	// and the program that did not give one is still running. Sent to the tray for
	// this, a reader loses what they just asked for.
	"msg.timeout": {"这次请求超时，程序仍在运行，可以再试一次。",
		"This request timed out. The program is still running, so try again."},
	"msg.saving":      {"正在保存…", "Saving..."},
	"msg.unsaved":     {"有未保存的修改", "Unsaved changes"},
	"msg.confirmQuit": {"确定退出程序吗？退出不会注销校园网登录。", "Quit the application? This does not log the campus session out."},
	"msg.confirmReload": {
		"重新载入会丢弃未保存的修改。继续吗？",
		"Reloading discards unsaved changes. Continue?"},
	"msg.noStatus": {"尚无检测结果", "No check has finished yet"},
	"msg.quitDone": {"程序已退出，此页面可以关闭。", "The application has quit. This page can be closed."},
	"msg.confirmRemove": {
		"删除账号 {0}？该账号的密码也会从配置里移除。",
		"Remove account {0}? Its password is removed from the configuration as well."},

	"wizard.title": {"首次使用，先完成基本设置", "First run: finish the basic setup"},
	"wizard.step1": {"1. 选择界面语言", "1. Choose the interface language"},
	"wizard.step2": {"2. 填写账号和密码", "2. Enter the account and password"},
	"wizard.step3": {"3. 选择服务类型", "3. Pick the service type"},
	// What the wizard's picker is, for the reader a screen reader is speaking to: the
	// step line above it is a paragraph, and a paragraph is not a label.
	"field.serviceType": {"服务类型", "Service type"},
	"wizard.finish":     {"完成并开始自动登录", "Finish and start auto login"},
	// Skipping leaves the settings page, which is behind the wizard, as the way
	// in: not every machine is set up on the spot.
	"wizard.skip": {"以后再说", "Not now"},

	"err.accountsRequired":  {"至少需要一个账号", "At least one account is required"},
	"err.accountRequired":   {"账号不能为空", "Account is required"},
	"err.passwordRequired":  {"密码不能为空", "Password is required"},
	"err.passwordNotInFile": {"密码从文件读，文件里没有这个账号", "The password is read from a file, and that file does not name this account"},
	"err.noUsableEntry":     {"这个账号没有填写密码，或者已被停用", "This account has no password, or is disabled"},
	"err.intervalTooSmall":  {"检测间隔至少 5 秒", "The interval must be at least 5 seconds"},
	"err.intervalTooLarge": {
		"检测间隔最多 24 小时（86400 秒）",
		"The interval can be at most 24 hours (86400 seconds)"},
	"err.timeoutTooSmall": {"请求超时至少 2 秒", "The timeout must be at least 2 seconds"},
	"err.timeoutTooLarge": {
		"请求超时最多 15 分钟（900 秒）",
		"The timeout can be at most 15 minutes (900 seconds)"},
	"err.urlInvalid":   {"必须以 http:// 或 https:// 开头", "Must start with http:// or https://"},
	"err.probeInvalid": {"地址无效", "Invalid address"},
	"err.cidrInvalid": {
		"网段格式无效，应写成 10.9.0.0/16 这样的 CIDR",
		"Invalid range, write it as a CIDR such as 10.9.0.0/16"},
	"err.offCampusTooSmall": {
		"这个间隔上限至少 5 秒",
		"This cap must be at least 5 seconds"},
	"err.offCampusTooLarge": {
		"这个间隔上限最多 24 小时（86400 秒）",
		"This cap can be at most 24 hours (86400 seconds)"},
	"err.preferredMoveLimitInvalid": {
		"被拒次数不能为负数",
		"The number of refused moves cannot be negative"},
	"err.badRequest": {"请求格式错误", "Malformed request"},
	"err.saveFailed": {"保存失败，请查看日志", "Could not save, see the log"},
	"err.newerVersion": {"这份配置是更新版本的程序写的，本程序不会覆盖它。请先升级程序，或删掉文件里的 schemaVersion 键",
		"This config was written by a newer version of the program, which will not write over it. Update the program, or remove the schemaVersion key from the file"},
	// The reload's refusal is the one whose cause is in a file the reader can open, so
	// it names the file, what to do with it, and where the parser's own line went: a
	// refusal that says only "could not read the config" leaves them with nothing to do.
	"err.loadFailed": {
		"读取配置失败：先修好 config.json，再点一次「重新载入配置」；解析器的具体报错在日志里",
		"Could not read the config: fix config.json, then reload it again - the parser's own line is in the log"},
	"err.unknownAction": {"未知操作", "Unknown action"},
	"err.openPortal":    {"无法打开门户页面，请查看日志", "Could not open the portal page, see the log"},
	// The two buttons that hand a file to the desktop, and the log tail, are
	// answered as failures too: the page had no wording for them, so a shell that
	// refused said nothing at all and the button looked like one that worked.
	"err.openConfig":    {"无法打开配置文件，请查看日志", "Could not open the config file, see the log"},
	"err.openLog":       {"无法打开日志文件", "Could not open the log file"},
	"err.logUnreadable": {"日志读取失败，最近日志无法显示", "The log could not be read, so the recent lines cannot be shown"},
	// The startup entry lives outside config.json, so this is not a save that
	// failed: the file the desktop reads is the one that could not be written.
	"err.autostartFailed": {"开机自启的设置没有写入，请查看日志", "The startup entry was not written, see the log"},

	"retcode.0":  {"登录成功", "login accepted"},
	"retcode.1":  {"账号或密码不对", "wrong account or password"},
	"retcode.2":  {"该 IP 已经在线", "this IP is already online"},
	"retcode.3":  {"系统忙，请稍后再试", "portal busy, try again later"},
	"retcode.4":  {"发生未知错误", "unknown portal error"},
	"retcode.5":  {"REQ_CHALLENGE 失败", "REQ_CHALLENGE failed"},
	"retcode.6":  {"REQ_CHALLENGE 超时", "REQ_CHALLENGE timeout"},
	"retcode.7":  {"认证失败", "authentication failed"},
	"retcode.8":  {"认证超时", "authentication timeout"},
	"retcode.9":  {"下线失败", "logout failed"},
	"retcode.10": {"下线超时", "logout timeout"},
	"retcode.11": {"其他错误", "other error"},
}
