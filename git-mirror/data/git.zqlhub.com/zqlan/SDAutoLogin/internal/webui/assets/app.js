"use strict";

/* The address the page was opened with carried a token, which the server
   exchanged for a session before serving the page, so the address bar carries
   nothing. The cookie that session travels in is HttpOnly, so no script - this
   one included - can read it, and a page served from another port of 127.0.0.1
   cannot read it either. What this page repeats in the header of its own
   requests comes from the document instead: the server writes the token into a
   meta tag of the page it serves behind a session, and only behind one. */
const TOKEN_META = 'meta[name="sdauth"]';

function readToken() {
  const found = document.querySelector(TOKEN_META);
  return found ? found.getAttribute("content") || "" : "";
}

const token = readToken();

/* The address this page was opened with carried the token, and the server
   exchanged it for the session cookie before it served the page. What is left in
   the address bar is a secret kept in this browser's history for whoever uses the
   machine next, and it is not needed any more: the session travels in the cookie,
   and the token this page repeats in its requests is in the meta tag of the
   document. The address is rewritten in place - nothing is loaded and nothing is
   pushed onto the history, so the back button has nothing extra to return to. */
function dropTokenFromAddress() {
  if (location.search.indexOf("token=") < 0) return;
  history.replaceState(null, "", location.pathname);
  note("the address was cleaned of its token; the session cookie and the document carry it now");
}

const state = {
  i18n: {},
  config: null,
  status: {},
  operators: [],
  // errors is the program's answer to a save; localErrors is what this page has judged
  // for itself. They are shown the same way, and the program's word wins where the two
  // name the same field.
  errors: {},
  localErrors: {},
  dirty: false,
  configured: true,
};

const $ = (id) => document.getElementById(id);

/* Every decision this page makes that a reader could later ask about is written
   to the browser's console under this prefix, so a report of "the button did
   nothing" can be read back in the order it happened. */
function note(what, detail) {
  if (detail === undefined) console.log("[sdautologin] " + what);
  else console.log("[sdautologin] " + what, detail);
}

function t(key, ...args) {
  let out = state.i18n[key] || key;
  args.forEach((a, i) => { out = out.split("{" + i + "}").join(a); });
  return out;
}

/* A request that never answers is not an answer. The status poll asks every five
   seconds and nothing here had a deadline, so a program that stopped answering
   without closing its socket collected one more request in the air every five
   seconds, for as long as the tab stayed open. The deadline is one tier above the
   poll's own five seconds, so a slow answer is still an answer and only a hung
   one is given up on. */
const API_TIMEOUT_MS = 10000;

async function api(path, options) {
  const opts = options || {};
  opts.headers = Object.assign({ "X-Auth-Token": token }, opts.headers || {});
  if (opts.body) {
    opts.headers["Content-Type"] = "application/json";
  }
  // opts.timeoutMs is for the callers whose answer is known to take longer; every
  // other request, the status poll included, is given up on at the default.
  const wait = opts.timeoutMs || API_TIMEOUT_MS;
  const gate = new AbortController();
  opts.signal = gate.signal;
  const deadline = setTimeout(() => gate.abort(), wait);
  let resp;
  let data;
  try {
    resp = await fetch(path, opts);
    // Read inside the deadline as well: an answer whose body never arrives is the
    // same hang one step further along.
    data = await resp.json().catch(() => ({}));
  } catch (err) {
    /* The program quit, the idle service shut itself down, or the answer was
       given up on at the deadline. Callers must still get an answer instead of an
       exception, and they are told which of the two it was: a program that is
       slow is still running, and a page that tells its reader otherwise sends
       them to the tray for nothing. */
    return { ok: false, status: 0, data: {}, unreachable: true, aborted: timedOut(err, gate) };
  } finally {
    clearTimeout(deadline);
  }
  return { ok: resp.ok, status: resp.status, data };
}

/* timedOut says whether the request above was given up on rather than never
   reaching the program. An aborted fetch rejects with a DOMException named
   AbortError, and the controller is read as well: an engine that words the
   rejection differently still sets the flag. */
function timedOut(err, gate) {
  return gate.signal.aborted || (!!err && err.name === "AbortError");
}

/* The sign-in the page asks for is the one long answer here: the program makes up
   to six requests to the portal for it and waits its configured request timeout on
   each of them, and that sum is the deadline it promises its own reply inside. The
   page waits that long too - and never less than the default - so the two give up
   together, rather than the page dropping an answer the program is still working on
   and telling the reader to try again a login that did happen. */
const PORTAL_REQUESTS_PER_REPLY = 6;

function portalDeadlineMs() {
  const configured = Number(state.config && state.config.httpTimeoutSeconds) || 6;
  return Math.max(API_TIMEOUT_MS, configured * PORTAL_REQUESTS_PER_REPLY * 1000);
}

/* ---------- building blocks ---------- */

function el(tag, attrs, ...children) {
  const node = document.createElement(tag);
  Object.entries(attrs || {}).forEach(([key, value]) => {
    if (value === null || value === undefined || value === false) return;
    if (key === "class") node.className = value;
    else if (key === "text") node.textContent = value;
    else if (key === "dataset") Object.assign(node.dataset, value);
    else if (key === "value") node.value = value;
    else if (key.startsWith("on")) node.addEventListener(key.slice(2), value);
    else node.setAttribute(key, value === true ? "" : value);
  });
  children.flat().forEach((child) => {
    if (child !== null && child !== undefined) node.append(child);
  });
  return node;
}

function button(label, extra) {
  return el("button", { type: "button", class: "btn " + (extra || ""), text: label });
}

function iconButton(act, glyph, label, extra) {
  return el("button", {
    type: "button",
    class: "icon " + (extra || ""),
    title: label,
    "aria-label": label,
    dataset: { act },
    text: glyph,
  });
}

/* The service types are named in the language of the interface here, while the
   log and the command line keep the English names the portal's own dropdown
   uses. A suffix the dropdown does not list is shown as it is. */
const OPERATOR_KEYS = { "": "op.campus", "@zgyd": "op.zgyd", "@cucc": "op.cucc", "@ctc": "op.ctc" };

function operatorName(suffix) {
  if (OPERATOR_KEYS[suffix]) return t(OPERATOR_KEYS[suffix]);
  const known = state.operators.find((op) => op.Suffix === suffix);
  return known ? known.Name : suffix;
}

/* ---------- text and language ---------- */

function applyI18n() {
  document.querySelectorAll("[data-i18n]").forEach((node) => {
    node.textContent = t(node.dataset.i18n);
  });
  document.querySelectorAll("[data-i18n-ph]").forEach((node) => {
    node.placeholder = t(node.dataset.i18nPh);
  });
  // The rows the script draws are named rather than labelled, and the name is the
  // table's like every other word on the page: a name written once in the language
  // the page had when the row was drawn would be the one piece of the page left in
  // the old language after a switch.
  document.querySelectorAll("[data-i18n-aria]").forEach((node) => {
    const number = node.dataset.i18nAriaN;
    node.setAttribute("aria-label",
      number === undefined ? t(node.dataset.i18nAria) : t(node.dataset.i18nAria, number));
  });
  document.title = t("app.name");
}

function applyLang(code) {
  document.documentElement.lang = code === "zh" ? "zh-CN" : "en";
}

/* The string table arrives with the bootstrap response, so a page whose
   bootstrap failed has to take the language from the browser. Both wordings
   live here: there is no table to read, and nowhere to type a token. They are
   the msg.stale wording, and the assets test holds them to it. */
function bootFailedText() {
  if ((navigator.language || "").toLowerCase().startsWith("zh")) {
    return "设置页已失效，请从托盘重新打开。";
  }
  return "This page is no longer valid, open it again from the tray.";
}

/* The autostart entry lives outside config.json, it is toggled on its own. Three
   answers come back - there is one, there is none, and it could not be read - so
   the box is drawn from both fields. The third one is a box that asserts neither,
   with the line under it saying why: a frame around an entry nobody could read. */
function applyAutostart(entry) {
  const box = $("f-autostart");
  const known = !!(entry && entry.known);
  box.indeterminate = !known;
  $("f-autostart-unknown").hidden = known;
  if (!known) return;
  box.checked = !!entry.enabled;
}

/* ---------- the login list ---------- */

function applyConfig(cfg) {
  state.config = cfg;
  $("f-interval").value = cfg.checkIntervalSeconds;
  $("f-timeout").value = cfg.httpTimeoutSeconds;
  $("f-offcampus").value = cfg.offCampusCheckSeconds;
  $("f-movelimit").value = cfg.preferredMoveLimit;
  $("f-portal").value = cfg.portalBaseUrl || "";
  $("f-eportal").value = cfg.eportalUrl || "";
  $("f-prefix").value = cfg.accountPrefix || "";
  $("f-jsversion").value = cfg.jsVersion || "";
  $("f-remember").checked = !!cfg.rememberPassword;
  $("f-passwordfile").value = cfg.passwordFile || "";
  $("f-autologin").checked = !!cfg.autoLogin;
  $("f-internet").checked = !!cfg.checkInternet;
  $("f-verbose").checked = !!cfg.verboseLog;
  $("f-preferred").checked = !!cfg.switchToPreferredService;
  $("f-updates").checked = !!cfg.checkForUpdates;
  $("f-channel").value = cfg.updateChannel === "prerelease" ? "prerelease" : "stable";
  $("f-language").value = cfg.language || "auto";
  renderProbes(cfg.probeUrls || []);
  renderCIDRs(cfg.campusCIDRs || []);
  renderAccounts(cfg.accounts || []);
  // The boxes hold these values now, so what the page has to say about them is judged
  // again from scratch: a value that was wrong before a reload is not wrong any more, and
  // the save button follows the judgement rather than the history of the field.
  revalidate();
}

/* Which entries the reader has opened, by position. The list is rebuilt from the
   values in the DOM on every save, move and removal, so the set is read off the cards
   before they are thrown away and put back on the ones that follow. An entry starts
   closed: a list is scanned as rows, and three open forms at once is what made the
   card read as noise. */
let openCards = new Set();

function setCardOpen(card, open) {
  const body = card && card.querySelector(".account-body");
  const expand = card && card.querySelector('[data-act="expand"]');
  if (!body || !expand) return;
  body.hidden = !open;
  expand.setAttribute("aria-expanded", open ? "true" : "false");
}

function renderAccounts(accounts, focusFirst) {
  const list = $("accountList");
  if (list.children.length) {
    openCards = new Set(Array.from(list.children)
      .filter((card) => {
        const body = card.querySelector(".account-body");
        return body && !body.hidden;
      })
      .map((card) => Number(card.dataset.index)));
  }
  list.innerHTML = "";
  accounts.forEach((entry, index) => list.append(accountCard(entry, index, openCards.has(index))));
  $("acctEmpty").hidden = accounts.length > 0;
  $("acctWarn").hidden = !(accounts.length > 0 && accounts.every((entry) => entry.disabled));
  applyErrors(focusFirst);
  applyStatusBadges(state.status);
  updateEntryActions();
}

// The test button and the switch ask the running program, whose list is keyed by
// position, so an entry just moved or edited is not what it uses yet: both wait for a save.
function updateEntryActions() {
  Array.from(document.querySelectorAll('#accountList [data-act="test"]')).forEach((node) => {
    const index = Number(node.closest(".account").dataset.index);
    const entry = state.config && state.config.accounts && state.config.accounts[index];
    const off = !!(entry && entry.disabled);
    node.disabled = off || state.dirty;
    node.title = off ? t("acct.disabled") : state.dirty ? t("acct.test.dirty") : "";
  });
  Array.from(document.querySelectorAll('#accountList [data-act="switchService"], #accountList .preferred-isp'))
    .forEach((node) => {
      node.disabled = state.dirty;
      node.title = state.dirty ? t("acct.switch.dirty") : "";
    });
}

function accountCard(entry, index, open) {
  const isps = entry.isps && entry.isps.length ? entry.isps : [""];

  // Where the server said this entry's password comes from. "file" means it is
  // read from the file the configuration names, so the field below is closed,
  // and the note under it names that file.
  const source = entry.passwordSource || "";
  const fromFile = source === "file";
  const passwordFile = (state.config && state.config.passwordFile) || "";

  const number = el("span", { class: "account-no", text: String(index + 1) });
  const grip = el("span", { class: "grip", title: t("acct.drag"), "aria-hidden": "true", text: "⠿" });
  const card = el("article", {
    class: "account",
    dataset: { index: String(index), source: source },
  });

  // The chevron that opens the fields, and the small actions that belong to the entry
  // rather than to one of its fields: those moved into the body, with the fields.
  const bodyID = "acct-" + index + "-body";
  const expand = el("button", {
    type: "button",
    class: "account-expand",
    "aria-label": t("acct.card", index + 1),
    "aria-expanded": open ? "true" : "false",
    "aria-controls": bodyID,
    dataset: { act: "expand" },
  }, el("span", { class: "chev", "aria-hidden": "true", text: "▸" }));

  const tools = el("div", { class: "account-tools" },
    iconButton("up", "↑", t("acct.up")),
    iconButton("down", "↓", t("acct.down")),
    iconButton("remove", "×", t("acct.remove"), "danger"));

  const head = el("div", { class: "account-head" },
    grip,
    number,
    el("span", {
      class: "account-title",
      text: entry.username || t("acct.card", index + 1),
    }),
    // The three states an entry can be in besides usable: the session is on it,
    // the portal refused it for a while, or it is switched off.
    el("span", { class: "badge active", text: t("acct.active"), hidden: true }),
    el("span", { class: "badge skipped", hidden: true }),
    el("span", { class: "badge off", text: t("acct.disabled"), hidden: !entry.disabled }),
    el("div", { class: "spacer" }),
    el("label", { class: "switch" },
      el("input", {
        type: "checkbox",
        dataset: { field: "enabled" },
        checked: !entry.disabled,
        onchange: markDirty,
      }),
      el("span", { text: t("acct.enabled") })),
    // What the row keeps: the two things a list is scanned for - the name, and whether
    // the entry is switched on - and the one control that opens the rest. The order and
    // the removal of an entry moved into the body with the fields they act on.
    expand);

  const usernameID = "acct-" + index + "-username";
  const passwordID = "acct-" + index + "-password";

  const username = el("input", {
    id: usernameID,
    autocomplete: "off",
    spellcheck: "false",
    value: entry.username || "",
    oninput: markDirty,
    dataset: { field: "username" },
  });

  // The page is never given the stored password: an empty field means "keep the
  // stored one", and what the reader typed is put back as the card is rebuilt.
  // One the server reads from a file is not the page's to write, so that field
  // is closed instead, and the note below it names the file.
  const password = el("input", {
    id: passwordID,
    type: "password",
    autocomplete: "off",
    value: entry.password || "",
    placeholder: fromFile ? null
      : source ? t("field.password.keep") : t("field.password"),
    disabled: fromFile,
    oninput: markDirty,
    dataset: { field: "password" },
  });

  const show = button(t("field.show"), "ghost");
  show.dataset.act = "show";
  // Nothing to reveal in a field that is closed and holds nothing.
  show.disabled = fromFile;

  // What the card says instead of the field when a password comes from a file.
  // A file named for this run alone leaves no path for the note to name.
  const passwordNote = !fromFile ? null
    : passwordFile ? t("field.password.fromFile", passwordFile)
      : t("field.password.fromFile.unnamed");

  const chips = el("div", { class: "chips", dataset: { chips: "" } },
    isps.map((suffix) => chip(suffix)));

  const picker = servicePicker(isps, index);
  const custom = el("input", {
    class: "custom-suffix",
    hidden: true,
    spellcheck: "false",
    "aria-label": t("acct.customFor", index + 1),
    placeholder: t("acct.custom.ph"),
    dataset: { act: "custom" },
    onkeydown: (event) => {
      if (event.key === "Enter") {
        event.preventDefault();
        addCustomSuffix(card);
      }
    },
    onblur: (event) => {
      if (event.target.value.trim() !== "") addCustomSuffix(card);
    },
  });

  const test = button(t("acct.test"), "ghost");
  test.dataset.act = "test";
  const testResult = el("div", { class: "test-result", hidden: true });

  // Shown only on the card the session is on, and only while its entry lists
  // another service type to move it to; applyStatusBadges decides both from the
  // status it is handed.
  const switchButton = button(t("acct.preferred.btn"), "ghost");
  switchButton.dataset.act = "switchService";
  // The one way out the program cannot take itself: the portal's own page, for
  // signing the session out while the portal refuses to sign in again. It belongs
  // to the refusal, so it is created hidden and renderPreferred uncovers it there.
  const portalButton = button(t("acct.preferred.portal"), "ghost");
  portalButton.dataset.act = "openPortal";
  portalButton.hidden = true;
  const preferred = el("div", { class: "account-preferred", hidden: true },
    el("p", { class: "hint preferred-line" }),
    el("div", { class: "preferred-actions" },
      el("span", { class: "preferred-target", text: t("acct.preferred.choose") }),
      el("select", { class: "preferred-isp" }),
      switchButton,
      portalButton));

  const body = el("div", { class: "account-body", id: bodyID, hidden: !open },
    row(usernameID, t("field.account"), username, t("field.account.hint"), "accounts." + index + ".username"),
    row(passwordID, t("field.password"), el("div", { class: "input-row" }, password, show),
      passwordNote, "accounts." + index + ".password"),
    // The service types are answered for by position, one chip at a time, so the
    // row carries one error line for the whole list.
    row(null, t("acct.services"), el("div", { class: "services" },
      chips,
      el("div", { class: "service-add" }, picker, custom),
      el("p", { class: "hint", text: t("acct.services.hint") })), null,
      "accounts." + index + ".isps"),
    el("div", { class: "account-foot" }, test, tools, preferred, testResult));

  card.append(head, body);
  return card;
}

function row(labelID, label, control, hint, errorKey) {
  return el("div", { class: "row" },
    el("label", { class: "row-label", for: labelID, text: label }),
    el("div", { class: "row-body" },
      control,
      hint ? el("p", { class: "hint", text: hint }) : null,
      errorKey ? el("p", { class: "error", dataset: { error: errorKey } }) : null));
}

// A chip is one service type of one account, dragged or moved with the arrow keys
// while focused, because their order is the order the portal is asked in.
function chip(suffix) {
  return el("span", {
    class: "chip",
    draggable: "true",
    tabindex: "0",
    title: t("acct.services"),
    dataset: { suffix },
  },
    el("span", { class: "chip-name", text: operatorName(suffix) }),
    el("button", {
      type: "button",
      class: "chip-x",
      title: t("btn.remove"),
      "aria-label": t("btn.remove"),
      dataset: { act: "unservice" },
      text: "×",
    }));
}

/* The picker and the suffix box beside it are drawn once per account and are named
   after the card they are on: three cards say "Add a service type" otherwise, and a
   reader who cannot see which card the focus is in hears the same name three times.
   The number is the card's, which is also the order the entries are tried in. */
function servicePicker(chosen, index) {
  const select = el("select", {
    class: "picker",
    "aria-label": t("acct.addServiceFor", index + 1),
    dataset: { act: "service-picker" },
  });
  select.append(el("option", { value: "__add", text: t("acct.addService") }));
  state.operators.forEach((op) => {
    if (chosen.includes(op.Suffix)) return;
    select.append(el("option", { value: op.Suffix, text: operatorName(op.Suffix) }));
  });
  select.append(el("option", { value: "__custom", text: t("acct.custom") }));
  return select;
}

/* ---------- reading and writing the list ---------- */

function collect() {
  const accounts = Array.from($("accountList").children).map((card) => ({
    username: card.querySelector('[data-field="username"]').value.trim(),
    password: card.querySelector('[data-field="password"]').value,
    // Where the server said this entry's password comes from. It is carried
    // through a rebuild, so a card keeps saying it across a move or a removal.
    passwordSource: card.dataset.source || "",
    disabled: !card.querySelector('[data-field="enabled"]').checked,
    isps: Array.from(card.querySelectorAll(".chip")).map((node) => node.dataset.suffix),
  }));
  return {
    accounts,
    rememberPassword: $("f-remember").checked,
    passwordFile: $("f-passwordfile").value.trim(),
    portalBaseUrl: $("f-portal").value.trim(),
    eportalUrl: $("f-eportal").value.trim(),
    accountPrefix: $("f-prefix").value,
    checkIntervalSeconds: parseInt($("f-interval").value, 10) || 0,
    httpTimeoutSeconds: parseInt($("f-timeout").value, 10) || 0,
    offCampusCheckSeconds: parseInt($("f-offcampus").value, 10) || 0,
    preferredMoveLimit: readMoveLimit(),
    autoLogin: $("f-autologin").checked,
    switchToPreferredService: $("f-preferred").checked,
    checkForUpdates: $("f-updates").checked,
    updateChannel: $("f-channel").value,
    checkInternet: $("f-internet").checked,
    verboseLog: $("f-verbose").checked,
    probeUrls: readProbes(),
    campusCIDRs: readCIDRs(),
    jsVersion: $("f-jsversion").value.trim(),
    language: $("f-language").value,
  };
}

/* requestBody is what a save sends: the cards as collect reads them, without
   the source of a password. That source is the server's word about an entry,
   read to draw the card and not something the page has to say back. */
function requestBody() {
  const body = collect();
  body.accounts.forEach((entry) => { delete entry.passwordSource; });
  return body;
}

/* accountsBrief is the list as a console line: the name of each entry and
   whether it carries a password, so a refused save can be read back without the
   passwords ever being written down. */
function accountsBrief(accounts) {
  return accounts.map((entry, i) =>
    "#" + (i + 1) + " " + (entry.username || "(no account)") +
    (entry.password ? " password=set" : " password=empty"));
}

/* redraw rebuilds the list from the values read out of the DOM; every change to
   the order, the services or the account count ends here. */
function redraw(accounts) {
  state.config.accounts = accounts;
  renderAccounts(accounts);
  markDirty();
}

function addAccount() {
  const accounts = collect().accounts;
  accounts.push({ username: "", password: "", isps: [""] });
  redraw(accounts);
  // The entry the reader just asked for is opened: a new row with its fields put away
  // would answer the click with nothing, and the focus has to land in the first field.
  const last = $("accountList").lastElementChild;
  if (last) {
    setCardOpen(last, true);
    last.querySelector('[data-field="username"]').focus();
  }
}

function removeAccount(index) {
  const accounts = collect().accounts;
  confirmDialog(t("msg.confirmRemove", accounts[index].username || t("acct.card", index + 1)))
    .then((yes) => {
      if (!yes) return;
      accounts.splice(index, 1);
      state.status = Object.assign({}, state.status, { entryIndex: -1, skipped: [] });
      redraw(accounts);
    });
}

// moveAccount swaps one entry with its neighbour; the position in this list is
// the priority.
function moveAccount(index, delta) {
  const accounts = collect().accounts;
  const to = index + delta;
  if (to < 0 || to >= accounts.length) return;
  const moved = accounts.splice(index, 1)[0];
  accounts.splice(to, 0, moved);
  state.status = Object.assign({}, state.status, { entryIndex: -1, skipped: [] });
  redraw(accounts);
}

function renumber() {
  Array.from($("accountList").children).forEach((card, i) => {
    const badge = card.querySelector(".account-no");
    if (badge) badge.textContent = String(i + 1);
  });
}

function addService(card, suffix) {
  const chips = card.querySelector("[data-chips]");
  const chosen = Array.from(chips.children).map((node) => node.dataset.suffix);
  if (chosen.includes(suffix)) return;
  chips.append(chip(suffix));
  markDirty();
}

function addCustomSuffix(card) {
  const input = card.querySelector('[data-act="custom"]');
  const suffix = input.value.trim();
  input.value = "";
  input.hidden = true;
  if (suffix === "") return;
  addService(card, suffix);
  // The picker was built before this suffix existed, so it is rebuilt to drop
  // the suffix that was just added.
  refreshPicker(card);
}

function refreshPicker(card) {
  const chosen = Array.from(card.querySelectorAll(".chip")).map((node) => node.dataset.suffix);
  const old = card.querySelector('[data-act="service-picker"]');
  old.replaceWith(servicePicker(chosen, Number(card.dataset.index)));
  // A suffix that is already there is dropped from the picker, so a select that
  // was showing it has to go back to the placeholder.
  const picker = card.querySelector('[data-act="service-picker"]');
  picker.value = "__add";
}

/* ---------- status ---------- */

function entryLabel(index, usedSuffix) {
  const cfg = state.config;
  if (!cfg || !cfg.accounts || index < 0 || index >= cfg.accounts.length) return "-";
  const entry = cfg.accounts[index];
  const all = entry.isps && entry.isps.length ? entry.isps : [""];
  const isps = usedSuffix === undefined ? all : [usedSuffix];
  return (entry.username || t("acct.card", index + 1)) + " (" + isps.map(operatorName).join(", ") + ")";
}

// activeEntryLabel names the entry the session is on, with the single service
// type it is on. The program reads that off the account the portal echoes: a
// suffix the echo does not carry is one the login did not send.
// checkedAgo says how long ago the round that produced the rest of the status
// read the portal. The program counts those seconds itself, on a clock a change of
// this machine's time cannot move, and checkedAgoS is that count; the stamp alone is
// read against the reader's own clock, so after the time is set forward it would say a
// reading that arrived a second ago is hours old. A program older than that field sends
// no count and the stamp is used instead, clamped at zero so a clock set back is never
// reported as a reading from the future. An unparseable or absent stamp reads as "—",
// never as "just now", which would be a claim the page cannot make.
function checkedAgo(st) {
  if (!st || !st.checkedAt) return "—";
  const counted = typeof st.checkedAgoS === "number" && isFinite(st.checkedAgoS) && st.checkedAgoS >= 0
    ? Math.round(st.checkedAgoS)
    : null;
  const then = Date.parse(st.checkedAt);
  const seconds = counted !== null ? counted
    : isNaN(then) ? null
      : Math.max(0, Math.round((Date.now() - then) / 1000));
  if (seconds === null) return "—";
  if (seconds < 60) return t("status.checkedAgo", seconds);
  return t("status.checkedMin", Math.round(seconds / 60));
}

function activeEntryLabel(st) {
  if (!st || typeof st.entryIndex !== "number" || st.entryIndex < 0) return "-";
  const cfg = state.config;
  if (!cfg || !cfg.accounts || st.entryIndex >= cfg.accounts.length) return "-";
  // The service type is known only while a session has been read, in the online
  // state: otherwise the entry is named with the types it may be used with, as
  // for a status that carries no service type.
  if (st.state === "online" && typeof st.usedIsp === "string") {
    return entryLabel(st.entryIndex, st.usedIsp);
  }
  return entryLabel(st.entryIndex);
}

function formatWait(seconds) {
  if (seconds < 60) return seconds + "s";
  return Math.floor(seconds / 60) + ":" + String(seconds % 60).padStart(2, "0");
}

// renderUpdate is the line the last look for a newer release left. The wording
// comes from the program and not from the table here: it is the same line
// the log and the update command carry, and it names versions and a file path.
// What is left to this page is the case where no look has happened.
function renderUpdate(up) {
  const field = $("abUpdate");
  if (!field) return;
  if (!up) {
    field.textContent = t("about.update.idle");
    field.classList.remove("bad");
    return;
  }
  field.textContent = up.installed ? up.message + " (" + up.installed + ")" : up.message;
  // A newer release this copy cannot take is worth marking, since the reader has
  // to do it themselves.
  field.classList.toggle("bad", !!up.newer && (!up.signed || !up.installable));
}

function wireUpdateButton() {
  const btn = $("btnCheckUpdate");
  if (!btn) return;
  btn.addEventListener("click", async () => {
    btn.disabled = true;
    const field = $("abUpdate");
    if (field) field.textContent = t("state.checking");
    try {
      // act() is the one reading of a refusal on this page: what the program
      // named beside it, and msg.stale for a page whose session is gone. Guessing
      // a reason here told a reader whose page had gone stale that their request
      // was malformed.
      if (!await act("checkUpdate", "err.noUpdater")) return;
      // The look runs on its own, so what it found arrives with a later poll and
      // not with this reply. The row above holds the place until then.
    } finally {
      btn.disabled = false;
    }
  });
}

function applyStatusBadges(st) {
  if (!st) return;
  Array.from($("accountList").children).forEach((card) => {
    const index = Number(card.dataset.index);
    const active = card.querySelector(".badge.active");
    const skipped = card.querySelector(".badge.skipped");
    if (active) {
      active.hidden = st.entryIndex !== index;
      active.textContent = t("acct.active");
    }
    if (skipped) {
      const why = (st.skipped || []).find((item) => item.index === index);
      skipped.hidden = !why;
      if (why) {
        // The portal's answer is localised by its ret_code, and one this program
        // has never seen is shown as the portal wrote it.
        const reason = state.i18n["retcode." + why.retCode] || why.message;
        skipped.textContent = t("acct.skipped", formatWait(why.retryInS), reason);
      }
    }
    // The card of the account the session is on: where the session is, where the
    // entry says it should be, and the way to move it there. The line also says
    // whether the program's own attempt was refused, visible nowhere else.
    renderPreferred(card, st, index);
  });
  updateSummary();
}

// renderPreferred fills in the move-the-session block of one card.
function renderPreferred(card, st, index) {
  const block = card.querySelector(".account-preferred");
  if (!block) return;
  // Only the card of the entry the session is on, and only while that session is
  // up: the block is about a session that exists, not about other cards.
  const targets = st.state === "online" && st.entryIndex === index ? switchTargets(st, index) : [];
  // Written only when the answer changes: this runs for every card on every
  // refresh, and a line per poll would bury everything else in the console.
  const shows = targets.length > 0;
  if (block.hidden === shows) {
    note(shows
      ? "card " + (index + 1) + " offers moving the session onto another service type"
      : "no card offers moving the session", {
      state: st.state,
      entryIndex: st.entryIndex,
      usedIsp: st.usedIsp,
      preferredIsp: st.preferredIsp,
      targets,
      refused: !!st.switchRefused,
    });
  }
  block.hidden = !shows;
  if (!shows) return;

  const select = block.querySelector(".preferred-isp");
  // What the reader picked is kept while it is still one of the ways out, because
  // the list is rebuilt on every status refresh. An empty value is the campus
  // network itself, so the first render is told apart by the select having no options.
  const picked = select.options.length ? select.value : null;
  select.replaceChildren(...targets.map((suffix) =>
    el("option", { value: suffix, text: operatorName(suffix) })));
  const wanted = st.preferredIsp || "";
  select.value = picked !== null && targets.includes(picked) ? picked
    : targets.includes(wanted) ? wanted
      : targets[0];

  const line = block.querySelector(".preferred-line");
  const refused = st.switchRefused;
  line.classList.toggle("attention", !!refused);
  // The portal page is offered with the refusal and nowhere else: without one
  // there is nothing on the portal to go and do.
  const portalButton = block.querySelector('[data-act="openPortal"]');
  if (portalButton) portalButton.hidden = !refused;
  if (refused) {
    // The portal's answer is localised by its ret_code, the way the login self
    // test localises it.
    const reason = state.i18n["retcode." + (refused.retCode || "")] || refused.message || "";
    line.textContent = t("acct.preferred.refused", operatorName(select.value), reason);
    return;
  }
  const used = st.usedIsp || "";
  line.textContent = used === wanted
    ? t("acct.preferred.same", operatorName(used))
    : t("acct.preferred.now", operatorName(used), operatorName(wanted));
}

function switchTargets(st, index) {
  const cfg = state.config;
  if (!cfg || !cfg.accounts || index < 0 || index >= cfg.accounts.length) return [];
  const entry = cfg.accounts[index];
  const isps = entry.isps && entry.isps.length ? entry.isps : [""];
  const used = typeof st.usedIsp === "string" ? st.usedIsp : "";
  return isps.filter((suffix) => suffix !== used);
}

function updateSummary() {
  const count = $("accountList").children.length;
  const label = activeEntryLabel(state.status);
  $("acctSummary").textContent = label === "-"
    ? t("acct.summaryOnly", count)
    : t("acct.summary", count, label);
}

/* renderDegraded is the line above the readings for a session that is up on a
   service type other than the first one of its entry, and the button that asks for
   that first one again. The session works, so this is a line and not a dialog:
   nothing is stopped while it is shown. */
function renderDegraded(st) {
  const banner = $("degradedBanner");
  /* Both service types have to have been answered before anything is said. An
     older program's payload carries neither field, and "" is the campus network
     rather than an unknown answer, so the two are told apart by the field being a
     string at all - not by its value. */
  const shows = !!st.degraded &&
    typeof st.degradedTo === "string" && typeof st.preferred === "string";
  // Written only when the answer changes: this runs on every poll, and a line each
  // time would bury everything else in the console.
  if (banner.hidden === shows) {
    note(shows
      ? "the session fell back off the service type its entry puts first, showing the way back"
      : "the session is on the service type its entry puts first, nothing to show", {
      state: st.state,
      degradedTo: st.degradedTo,
      preferred: st.preferred,
      refused: !!st.preferredRefused,
    });
  }
  banner.hidden = !shows;
  if (!shows) return;

  const preferred = operatorName(st.preferred);
  let line = t("degraded.now", operatorName(st.degradedTo), preferred);
  /* The program has spent the attempts the configuration allows and stopped
     trying on its own. The button stays: an attempt by hand is not one of those,
     and whether to keep asking is the reader's to decide. */
  if (st.preferredRefused) line += " " + t("degraded.givenUp", st.preferredRefusals || 0);
  $("degradedText").textContent = line;
  const button = $("btnRetryPreferred");
  button.textContent = t("degraded.retry", preferred);
  /* The suffix is kept on the button, so a click asks for the service type the
     line in front of the reader names, and not for one read off a later poll. */
  button.dataset.isp = st.preferred;
}

/* hideUnknownReadings leaves the items of the strip that have no reading out of it, and
   answers how many are left. The page is polled before the first round has finished, so
   the first screen used to be six dashes and one stamp: a row that says nothing about
   the program and takes the height of a row that would. */
function hideUnknownReadings() {
  let known = 0;
  Array.from(document.querySelectorAll(".status-item")).forEach((item) => {
    const reading = item.querySelector("span");
    const value = reading ? reading.textContent : "";
    const shows = value !== "" && value !== "-";
    item.hidden = !shows;
    if (shows) known++;
  });
  return known;
}

/* The line under the strip is the next step and not the state again. The pill already
   carries the state's word, so a sentence that opens with that word is cut back to what
   follows it: "Portal trouble: the portal cannot be reached" printed under itself said one
   thing twice, in two lines, and the second line was the one with the way out in it.
   The rule is a prefix rule and only a prefix rule, which is where it can stop working: it
   does nothing when the two wordings differ by punctuation, when the state's word is not
   the word the sentence opens with (a state of "Error" above a sentence beginning "Portal
   trouble"), or when the sentence shown is the program's own English. In those cases the
   line is drawn whole - a duplicate is better than a sentence with its subject cut off. */
function withoutLead(text, lead) {
  if (!text || !lead) return text;
  if (!text.startsWith(lead)) return text;
  return text.slice(lead.length).replace(/^[\s:,.·;—-]+/, "");
}

function renderStatus(st) {
  state.status = st || {};
  const code = st.state || "checking";
  $("statePill").dataset.state = code;
  // A session that is up and that the program could not move where the login
  // list says it should be needs a reader: the state reads as "nothing to do".
  const refused = st.switchRefused;
  $("statePill").classList.toggle("attention", !!refused);
  // What this reading amounts to, when the state's own word would say the wrong thing:
  // a machine the gate judged away from the campus network is either a machine carried
  // out of the building or one whose address is outside the configured ranges while the
  // portal answers, and calling the second "cannot reach the portal" sends the reader to
  // look for a fault that is not there. The situation's word wins when there is one.
  const situationWord = st.situationWord && state.i18n[st.situationWord] ? state.i18n[st.situationWord] : "";
  const situationNext = st.situationNext && state.i18n[st.situationNext] ? state.i18n[st.situationNext] : "";
  // The pill carries the state and, once something is signed in, who it is signed
  // in as: the account and the service type the session is on. That is the reading
  // looked at most, and the strip of readings is a row lower than it needs to be.
  const stateWord = situationWord || (state.i18n["state." + code] ? t("state." + code) : t("msg.noStatus"));
  const who = activeEntryLabel(st);
  let pill = who === "-" ? stateWord : stateWord + " · " + who;
  if (refused) pill += " · " + t("status.attention");
  $("stateText").textContent = pill;
  $("stEntry").textContent = activeEntryLabel(st);
  $("stClientIp").textContent = st.clientIp || "-";
  $("stAccount").textContent = st.account || "-";
  $("stSince").textContent = st.onlineSince || "-";
  $("stLastLogin").textContent = st.lastLoginAt || "-";
  $("stInternet").textContent = st.internetChecked
    ? (st.internetOk ? t("status.internetOk") : t("status.internetNo"))
    : "-";
  // The page polls faster than the loop runs and a round takes as long as the
  // portal does, so the age of this reading is shown and not left implied:
  // a state measured four minutes ago otherwise reads as the state right now.
  $("stChecked").textContent = checkedAgo(st);
  // What is not known yet is left out of the strip, and the line above the readings
  // stands in for the whole row while none of them is known.
  const known = hideUnknownReadings();
  // The notice line carries what the readings cannot: what the round amounted to, in
  // the language the interface was set to, and a refusal that needs a reader. The
  // refusal comes first, since it names the buttons that are the way out.
  //
  // The program's own sentence is English and written for the log, so it is not the
  // line: the situation's word and next step are, and the sentence itself goes into the
  // fold underneath, where a report can still take its numbers and its error.
  const notice = $("statusNotice");
  const detail = $("statusDetail");
  // A message the program has wording of its own for travels as a key, since the
  // bootstrap carries the whole table and a key is localised here like every other
  // string: the English sentence beside it is the log's, and showing it on a Chinese
  // page read "waiting for first check" out loud. Everything else is the sentence as
  // it is written, and the fold keeps it for a report.
  const keyed = st.messageKey && state.i18n[st.messageKey] ? state.i18n[st.messageKey] : "";
  const reason = keyed || st.message || st.lastError || "";
  const worded = situationWord ? (situationNext ? situationWord + " " + situationNext : situationWord)
    : situationNext;
  // One colour for the line, whatever the round did: the strip above it is where the
  // state's colour is spent (the dot), and a second red line under a red line is the
  // block saying "something is wrong" twice instead of saying what to do about it.
  notice.classList.remove("bad");
  if (refused) {
    notice.textContent = t("status.switchRefused",
      operatorName(st.preferredIsp || ""), operatorName(st.usedIsp || ""));
  } else if (worded) {
    notice.textContent = withoutLead(worded, stateWord);
  } else if (reason) {
    notice.textContent = withoutLead(reason, stateWord);
  } else {
    notice.textContent = "";
  }
  notice.hidden = !notice.textContent;
  // The stand-in is for a strip with nothing in it and nothing to say above it: with a
  // notice line up there, the strip is not the thing that is missing.
  $("statusNone").hidden = known > 0 || !notice.hidden;
  // Said to a reader who is not looking at the strip: what the pill says - the state,
  // and who the session is on - and the line above the readings, which is the part of
  // the strip that changed when something happened. Nothing else in the strip is said,
  // because the age of the reading moves on every poll and saying it would be the page
  // talking to itself every five seconds.
  announce([pill, notice.textContent].filter(Boolean).join(" · "));
  // Folded, and only when the line above is not already the program's own sentence.
  const shown = !!reason && reason !== notice.textContent;
  detail.hidden = !shown;
  if (shown) $("statusDetailText").textContent = reason;
  renderDegraded(state.status);
  renderUpdate(st.update);
  applyStatusBadges(state.status);
}

/* ---------- errors and toasts ---------- */

/* The config fields whose input id is not the field path the server answers with.
   The rest of the paths address the login list or a probe by position, and are
   read back below. */
const FIELD_INPUTS = {
  checkIntervalSeconds: "f-interval",
  httpTimeoutSeconds: "f-timeout",
  offCampusCheckSeconds: "f-offcampus",
  preferredMoveLimit: "f-movelimit",
  portalBaseUrl: "f-portal",
  eportalUrl: "f-eportal",
};

/* nearestSlot is the message slot for a field path, or the slot of the thing the
   path belongs to: the server names one probe of a list the page keeps one line
   for, and an entry of a list the page holds one error line for. */
function nearestSlot(field) {
  let path = field;
  for (;;) {
    const slot = document.querySelector('[data-error="' + path + '"]');
    if (slot) return slot;
    const cut = path.lastIndexOf(".");
    if (cut < 0) return null;
    path = path.slice(0, cut);
  }
}

/* fieldTarget is where one field path of a refusal is reported, which control it
   is marked on, and what the focus goes to. Every path config.Validate returns
   has all three, so no refusal is written where nothing can be seen. */
function fieldTarget(field) {
  const entry = field.match(/^accounts\.(\d+)\.(username|password)$/);
  if (entry) {
    const card = document.querySelector('.account[data-index="' + entry[1] + '"]');
    if (card) {
      const input = card.querySelector('[data-field="' + entry[2] + '"]');
      return {
        slot: card.querySelector('[data-error="' + field + '"]') || nearestSlot(field),
        control: input,
        focus: input,
      };
    }
  }

  const services = field.match(/^accounts\.(\d+)\.isps(?:\.(\d+))?$/);
  if (services) {
    const card = document.querySelector('.account[data-index="' + services[1] + '"]');
    if (card) {
      const row = card.querySelector("[data-chips]");
      const chips = Array.from(row.children);
      return {
        slot: card.querySelector('[data-error="accounts.' + services[1] + '.isps"]') ||
          nearestSlot(field),
        // A list of service types has no input to mark: the row of chips carries
        // the mark, and the focus goes to the chip the position names, or to the
        // first of them.
        control: row,
        focus: chips[Number(services[2] || 0)] || chips[0] || row,
      };
    }
  }

  const probe = field.match(/^probeUrls\.(\d+)$/);
  if (probe) {
    // readProbes drops the blank rows before the request is sent, so the position
    // the server reports is the position among the rows that hold an address.
    const filled = Array.from($("probeList").querySelectorAll("input"))
      .filter((input) => input.value.trim() !== "");
    const input = filled[Number(probe[1])] || filled[0] || $("btnAddProbe");
    return { slot: nearestSlot(field), control: input, focus: input };
  }

  const cidr = field.match(/^campusCIDRs\.(\d+)$/);
  if (cidr) {
    // readCIDRs drops the empty rows before the request is sent, so the position
    // the server reports is the position among the rows that hold a range.
    const filled = Array.from($("cidrList").querySelectorAll("input"))
      .filter((input) => input.value.trim() !== "");
    const input = filled[Number(cidr[1])] || filled[0] || $("btnAddCidr");
    return { slot: nearestSlot(field), control: input, focus: input };
  }

  const id = FIELD_INPUTS[field];
  const input = id ? $(id) : null;
  return { slot: nearestSlot(field), control: input, focus: input };
}

/* ---------- what this page can judge for itself ---------- */

/* The number boxes carry the bounds the configuration enforces, in the markup, and this
   reads them off the box rather than keeping a second copy of the two numbers. The
   refusal keys are the ones config.Validate answers with, so the line under a box is the
   sentence a save would have produced - it is only earlier, on the way out of the field
   instead of after the reader has asked to save. */
const NUMBER_FIELDS = [
  {
    id: "f-interval", field: "checkIntervalSeconds",
    tooSmall: "err.intervalTooSmall", tooLarge: "err.intervalTooLarge",
  },
  {
    id: "f-timeout", field: "httpTimeoutSeconds",
    tooSmall: "err.timeoutTooSmall", tooLarge: "err.timeoutTooLarge",
  },
  {
    id: "f-offcampus", field: "offCampusCheckSeconds",
    tooSmall: "err.offCampusTooSmall", tooLarge: "err.offCampusTooLarge",
  },
  // 0 is a value of its own - no limit - so this one has a floor and no ceiling.
  {
    id: "f-movelimit", field: "preferredMoveLimit",
    tooSmall: "err.preferredMoveLimitInvalid", tooLarge: "",
  },
];

const URL_FIELDS = [
  { id: "f-portal", field: "portalBaseUrl" },
  { id: "f-eportal", field: "eportalUrl" },
];

/* httpAddress is config.ValidHTTPURL on this side of the wire: an absolute http or https
   address, with no fragment - a query is added to it, so everything after a "#" would be
   dropped - and with no whitespace in it. */
function httpAddress(raw) {
  const value = String(raw || "").trim();
  if (value === "" || value.indexOf("#") >= 0) return false;
  if (/[\s\u0000-\u001f\u007f]/.test(value)) return false;
  return /^https?:\/\/[^/?#]+/i.test(value);
}

/* cidrRange is config.ValidCIDR: an address and a mask. The address is only checked where
   it can be checked without guessing - a dotted quad, or anything carrying a colon, which
   is an IPv6 address - so a range the program would have taken is never refused here. */
function cidrRange(raw) {
  const value = String(raw || "").trim();
  const cut = value.lastIndexOf("/");
  if (cut <= 0 || cut === value.length - 1) return false;
  const address = value.slice(0, cut);
  const mask = value.slice(cut + 1);
  if (!/^[0-9]+$/.test(mask)) return false;
  const bits = Number(mask);
  if (address.indexOf(":") >= 0) return bits <= 128;
  if (!/^[0-9]{1,3}(\.[0-9]{1,3}){3}$/.test(address)) return false;
  if (address.split(".").some((part) => Number(part) > 255)) return false;
  return bits <= 32;
}

/* numberRefusal names what is wrong with one number box, or "". An empty box is 0 to the
   save - collect reads it as 0 - and 0 is outside every one of these ranges. */
function numberRefusal(field) {
  const box = $(field.id);
  const raw = box.value.trim();
  const value = raw === "" ? 0 : Number(raw);
  if (!isFinite(value)) return field.tooSmall;
  if (box.min !== "" && value < Number(box.min)) return field.tooSmall;
  if (box.max !== "" && value > Number(box.max)) return field.tooLarge;
  return "";
}

/* localErrors is what this page can say about the form without asking the program. It is
   kept apart from state.errors, which is the program's answer to a save: the program is
   the one that decides, so its word wins where the two name the same field. */
function localErrors() {
  const errs = {};
  NUMBER_FIELDS.forEach((field) => {
    const key = numberRefusal(field);
    if (key) errs[field.field] = key;
  });
  URL_FIELDS.forEach((field) => {
    if (!httpAddress($(field.id).value)) errs[field.field] = "err.urlInvalid";
  });
  // The two lists answer for a row each, and the page keeps one line for the whole list:
  // the reader is told the list is wrong, and the program names the row when it is asked.
  const probes = Array.from($("probeList").querySelectorAll("input"));
  if (probes.some((input) => input.value.trim() !== "" && !httpAddress(input.value))) {
    errs.probeUrls = "err.probeInvalid";
  }
  const cidrs = Array.from($("cidrList").querySelectorAll("input"));
  if (cidrs.some((input) => input.value.trim() !== "" && !cidrRange(input.value))) {
    errs.campusCIDRs = "err.cidrInvalid";
  }
  return errs;
}

/* saveable says whether the save button is offered. A field this page has already judged
   is the whole of it: what the page lets through the program still refuses, and the
   program is the one that decides. */
function saveable() {
  return Object.keys(state.localErrors).length === 0;
}

function updateSaveGate() {
  const blocked = !saveable();
  const btn = $("btnSave");
  btn.disabled = blocked;
  btn.title = blocked ? t("msg.saveBlocked") : "";
}

/* revalidate runs the checks over the whole form and shows what they found. It runs on
   the way out of a field, and on every keystroke once something has been found, so a
   line that has been shown goes as soon as the value it is about is fixed. */
function revalidate() {
  state.localErrors = localErrors();
  applyErrors(false);
  updateSaveGate();
}

/* followField watches one control: the message appears when the reader leaves it, and
   follows the value while it is retyped after that. */
function followField(input) {
  if (!input) return;
  input.addEventListener("blur", revalidate);
  input.addEventListener("input", () => {
    if (Object.keys(state.localErrors).length) revalidate();
  });
}

/* applyErrors puts a refused save next to the fields it is about. A field the
   showing tab does not carry is reached by switching to its tab, and a message
   with nowhere to go is toasted, so a refusal is never silent. focusFirst is set
   by the save alone, the one caller that may move the reader to the field. */
function applyErrors(focusFirst) {
  document.querySelectorAll("[data-error]").forEach((node) => { node.textContent = ""; });
  document.querySelectorAll(".invalid").forEach((node) => node.classList.remove("invalid"));

  // What this page has judged for itself is shown the same way as what the program
  // answered, and the program's word wins where the two name the same field.
  const all = Object.assign({}, state.localErrors, state.errors);

  let shown = 0;
  let firstTarget = null;
  Object.entries(all).forEach(([field, key]) => {
    // The whole-request failure has no field: it is toasted below.
    if (field === "_") return;
    const target = fieldTarget(field);
    if (target.slot) {
      target.slot.textContent = t(key);
      shown++;
    }
    if (target.control) target.control.classList.add("invalid");
    if (!firstTarget && (target.slot || target.control)) firstTarget = target;
  });

  // The wizard lies over the whole page, so a message belonging to a field
  // underneath it cannot be seen: while it is open it carries the first one
  // itself, or a refused save would look like nothing happened.
  if (!$("wizard").hidden) {
    const key = Object.values(all)[0];
    const slot = document.querySelector('[data-error="wizard"]');
    if (key && slot) {
      slot.textContent = t(key);
      shown++;
    }
  } else if (firstTarget && focusFirst) {
    // The panel the message is in may not be the one showing, and a message
    // written into a hidden panel reads as no answer.
    const panel = (firstTarget.slot || firstTarget.control).closest(".panel");
    if (panel && !panel.classList.contains("active")) {
      switchTab(panel.id.replace(/^panel-/, ""));
    }
    // An entry whose fields are put away would take the focus into a closed body, and
    // the message would arrive with nothing on screen to read it: the card is opened
    // first, then the control takes the focus.
    const owner = firstTarget.focus && firstTarget.focus.closest(".account");
    if (owner) setCardOpen(owner, true);
    // The control that message is about takes the focus, and it is in the panel
    // just switched to.
    if (firstTarget.focus) firstTarget.focus.focus();
  }

  const generic = state.errors["_"];
  if (generic) {
    toast(t(generic), true);
  } else if (shown === 0) {
    // Nothing on the page could carry the message.
    const key = Object.values(all)[0];
    if (key) toast(t(key), true);
  }
}

/* ---------- what the page says out loud ---------- */

/* One place writes each live region, and it writes one line of text when it writes at
   all. The strip is redrawn on every poll, five seconds apart, and a region written
   with the same sentence each time says that sentence each time: only words that
   moved are worth saying, so the words are compared before they are written. The
   readings themselves are never redrawn for this - what changes is one text node in
   a region the eye cannot see. */
let spoken = "";
function announce(text) {
  const region = $("statusLive");
  if (!region || text === spoken) return;
  spoken = text;
  region.textContent = text;
}

/* The toast is the page's other answer, and the bar it appears on comes and goes with
   what it has to say: a region that enters the tree together with its text is not one
   every reader hears, which is why the wording is mirrored into a region that is
   always there. The same answer said twice - a save refused twice running - is still
   two answers, so a repeat carries a mark that changes the text without changing the
   words. */
function sayIt(text) {
  const region = $("toastLive");
  if (!region) return;
  region.textContent = region.textContent === text ? text + "\u200b" : text;
}

let toastTimer = null;
function toast(text, isError) {
  const node = $("toast");
  node.textContent = text;
  sayIt(text);
  node.classList.toggle("bad", !!isError);
  node.hidden = false;
  // The bar the toast is said on comes with it: a page with nothing to save still
  // has somewhere to put the answer, and this is it.
  syncActionbar();
  clearTimeout(toastTimer);
  toastTimer = setTimeout(() => {
    node.hidden = true;
    // The bar goes back to what the form says once the message has been read.
    syncActionbar();
  }, 6000);
}

/* The bar at the foot of the page exists to save, so it is drawn only while there
   is something to save, and while the page has a toast to say on it: an unchanged
   form has nothing to write, and the bar of a page with nothing to say would be a
   row of buttons over an empty answer.

   The stylesheet says the same thing with :has(), which the engine the program
   ships on reads in either of the two builds it runs in; this is the second half
   of that sentence, so a page whose engine does not know the selector hides the
   bar as well. Both read the same two facts - the badge the form raises, and the
   toast - so either one alone puts the bar where the other would. */
function syncActionbar() {
  const bar = document.querySelector(".actionbar");
  if (!bar) return;
  const show = state.dirty || !$("toast").hidden;
  if (show === !bar.hidden) return;
  // A bar that goes away under the keyboard would take the focus with it, and the
  // focus would land at the top of the page rather than where the reader was: it
  // goes back to the tab the page is showing, which is the line the column starts
  // from and where Tab picks the page up again.
  if (!show && bar.contains(document.activeElement)) {
    const showing = document.querySelector(".tab.active");
    if (showing) showing.focus();
  }
  bar.hidden = !show;
}

/* toastRefusal puts a refused request on screen the one way the whole page
   reads one: a page whose session is gone is not the same answer as a request
   this program could not take, and what the program said beats what the caller
   guessed. */
function toastRefusal(res, fallbackKey) {
  // The one status 0 that is not a page whose session is gone: the request was
  // given up on at its deadline, and the program that did not answer it is still
  // running. Sending the reader to the tray here loses what they just asked for.
  if (res.aborted) {
    toast(t("msg.timeout"), true);
    return;
  }
  // 403 is this program refusing this page's token, 0 never reached it: either
  // way the session is gone and the way back is the tray.
  if (res.status === 403 || res.status === 0) {
    toast(t("msg.stale"), true);
    return;
  }
  // handleAction names one key in error and handleConfig names one in errors._,
  // so both are read before the caller's guess, which is what is left when a
  // refusal names nothing at all.
  const data = res.data || {};
  toast(t(data.error || (data.errors && data.errors._) || fallbackKey), true);
}

/* act asks the program for one /api/action and reports a refusal the one way the
   whole page reads one. The buttons that only ask the program to do something
   outside itself - open a file, hand the portal to the browser, read the log -
   have no other sign that nothing happened, so `refusal` names what to say when
   the program refused the request or was never reached. Returns the reply's data,
   or null when there is nothing to show. */
async function act(action, refusal) {
  const res = await api("/api/action", {
    method: "POST",
    body: JSON.stringify({ action }),
  });
  if (res.unreachable || !res.ok) {
    toastRefusal(res, refusal);
    return null;
  }
  return res.data || {};
}

function markDirty() {
  state.dirty = true;
  $("dirtyBadge").hidden = false;
  syncActionbar();
  updateEntryActions();
}

/* ---------- dialogs ---------- */

/* One key presses one button. A key press is not one event: the keydown makes the
   click that activates a control - and, in a page that has a form, the submit that
   follows it - while the keypress and keyup that come after are delivered to
   whatever holds the focus by then. A box that takes the focus in the middle of that
   sequence is handed the rest of the key that opened it, so one Enter opened the exit
   box and pressed its own OK button, and one key had pressed two buttons.

   The focus still goes into the box - a dialog that does not take it is a dialog a
   keyboard reader has to hunt for - so what is dropped instead is the rest of the key
   that opened it. The next key is a key of its own and is not touched: pressing Enter
   on the box's OK button is still one Enter and one answer. */
let keyInFlight = "";

// The two keys that activate a control. Modifiers and arrows are left alone: a click
// made with Shift down is not a key press to be dropped.
const ACTIVATION_KEYS = { Enter: true, " ": true };

document.addEventListener("keydown", (event) => {
  keyInFlight = event.key;
}, true);

document.addEventListener("keyup", (event) => {
  if (event.key === keyInFlight) keyInFlight = "";
}, true);

/* dropTheRestOfThisKey is called by a control that has just taken the focus out of a
   key press: the tail of that key - its keypress, which makes a click, and its keyup,
   which makes one on the controls that activate there - is swallowed where it is
   delivered, so nothing is pressed by a key that has already pressed a button.

   A key that is held down is dropped with it: the repeats of a held Enter are further
   keydowns, and each of them would press the OK button the box has just focused. One
   press of a key answers once, however long it is held; the key after it is its own. */
function dropTheRestOfThisKey() {
  const key = keyInFlight;
  if (ACTIVATION_KEYS[key] !== true) return;
  keyInFlight = "";
  const drop = (event) => {
    if (event.key !== key) return;
    event.preventDefault();
    event.stopPropagation();
    if (event.type === "keyup") {
      document.removeEventListener("keydown", drop, true);
      document.removeEventListener("keypress", drop, true);
      document.removeEventListener("keyup", drop, true);
    }
  };
  // Registered after the keydown that is being handled has been delivered, so what
  // these three see is the tail of this key - its repeats, its keypress and its
  // keyup - and no other part of it.
  document.addEventListener("keydown", drop, true);
  document.addEventListener("keypress", drop, true);
  document.addEventListener("keyup", drop, true);
}

let confirmResolve = null;
// The control the box was opened from: the three callers are a button on the page -
// the card's remove, the reload, the quit - and the focus has to go back to it.
let confirmOpener = null;

function confirmDialog(text) {
  // Read before the focus moves into the box, since document.activeElement is the
  // box's own OK button from the line below on.
  const opener = document.activeElement;
  confirmOpener = opener && opener !== document.body && typeof opener.focus === "function"
    ? opener : null;
  $("confirmText").textContent = text;
  $("confirm").hidden = false;
  $("confirmYes").focus();
  // The box has the focus, so the rest of the key that opened it is on its way to
  // the OK button this line just focused: it is dropped before it gets there.
  dropTheRestOfThisKey();
  return new Promise((resolve) => { confirmResolve = resolve; });
}

function closeConfirm(answer) {
  if ($("confirm").hidden) return;
  $("confirm").hidden = true;
  // The focus goes back to the button that opened the box. A dialog that closes and
  // leaves the focus nowhere puts the reader back at the top of the page, with the
  // button they were on out of reach: the one they cancelled is where they were.
  const back = confirmOpener;
  confirmOpener = null;
  if (back && back.isConnected) back.focus();
  if (confirmResolve) {
    confirmResolve(answer);
    confirmResolve = null;
  }
}

/* The wizard lies over the whole page, so while it is up the page behind it is
   inert: Tab cannot reach a control the reader cannot see. The modals are left
   out of it, since one of them is the dialog in use. */
function setPageInert(on) {
  Array.from(document.body.children).forEach((node) => {
    if (node.classList.contains("modal")) return;
    // The live regions are not something the reader can reach or read: they carry what
    // the page says about itself, and a page made inert would go quiet behind a dialog
    // rather than stop taking keys.
    if (node.dataset.live) return;
    node.inert = on;
  });
}

function openWizard() {
  $("wizard").hidden = false;
  setPageInert(true);
  // The keyboard starts inside the dialog, on its first control.
  $("w-language").focus();
  // The same shape as the confirm box: a wizard opened from a key press hands the
  // tail of that key to the control it has just focused, so it is dropped here too.
  dropTheRestOfThisKey();
}

function closeWizard() {
  if ($("wizard").hidden) return;
  $("wizard").hidden = true;
  setPageInert(false);
}

/* ---------- saving ---------- */

async function submit() {
  const btn = $("btnSave");
  // The button is greyed while a field this page has judged is wrong; a click that still
  // arrives reports what is wrong instead of posting a request the program would refuse.
  if (!saveable()) {
    revalidate();
    return false;
  }

  btn.disabled = true;
  btn.textContent = t("msg.saving");
  const body = requestBody();
  note("saving " + body.accounts.length + " account(s)", accountsBrief(body.accounts));
  const res = await api("/api/config", { method: "POST", body: JSON.stringify(body) });
  // The button goes back to what the form says rather than to enabled: a refused save may
  // have left a field this page judges for itself wrong.
  btn.textContent = t("btn.save");
  updateSaveGate();
  if (res.unreachable) {
    note("the save did not reach the program: the page's session is gone");
    toast(t("msg.stale"), true);
    return false;
  }
  if (!res.ok || !res.data.ok) {
    state.errors = res.data.errors || { _: "err.saveFailed" };
    note("the save was refused", state.errors);
    renderAccounts(collect().accounts, true);
    return false;
  }
  note("the configuration was saved");
  state.errors = {};
  state.dirty = false;
  applyConfig(res.data.config);
  $("dirtyBadge").hidden = true;
  toast(t("msg.saved"));
  state.configured = true;
  closeWizard();
  refreshStatus();
  return true;
}

let warnedStale = false;
// warnedSlow is the same sentence for the other failure: a request given up on at
// its deadline. The program is still running there, so the reader is not sent to
// the tray - and since the poll keeps asking, the line is said once per run of
// timeouts rather than on every tick.
let warnedSlow = false;
// pageGone is the page that has been replaced by "the program has quit". The poll is
// stopped there, and this covers the request that was already on its way: every
// reading it would write belongs to an element the replaced page no longer has.
let pageGone = false;
// pollTimer is the interval that asks for the status, so the exit can stop it and
// the tab can stop it while nobody is looking at it.
let pollTimer = null;
// refreshing is the request that is still in the air. The poll asks every five
// seconds and an answer may take ten, so without this a program slow to answer
// collects one hanging request per tick; one at a time is all the page reads
// anyway.
let refreshing = false;

/* The poll is one interval, armed here and nowhere else: the tick a second copy
   would add is a second request every five seconds with no handle left to stop it. */
function startPoll() {
  if (pollTimer !== null) return;
  pollTimer = setInterval(refreshStatus, 5000);
}

function stopPoll() {
  if (pollTimer === null) return;
  clearInterval(pollTimer);
  pollTimer = null;
}

/* A tab nobody is looking at needs no reading: a page left open behind another one
   asked for the status every five seconds for as long as the machine was up.
   Hiding the tab pauses the poll; showing it again takes one reading at once - the
   present is what a reader coming back wants, not what they left - and re-arms the
   interval from there, so the next tick follows that reading.
   The exit wins over both: a page that has been replaced by "the program has quit"
   has nothing left to ask about, and a tab that comes back after it starts nothing. */
function watchVisibility() {
  document.addEventListener("visibilitychange", () => {
    if (pageGone) return;
    if (document.hidden) {
      stopPoll();
      note("the tab is hidden: the status poll is paused");
      return;
    }
    note("the tab is shown again: one reading now, then the poll");
    startPoll();
    refreshStatus();
  });
}

async function refreshStatus() {
  if (pageGone) return;
  // One request at a time: the tick that arrives while the last answer is still in
  // the air is dropped rather than queued behind it.
  if (refreshing) return;
  refreshing = true;
  let res;
  try {
    res = await api("/api/status");
  } finally {
    refreshing = false;
  }
  // The page may have been replaced while this request was in the air: writing a
  // reading into the page that replaced it is what put a TypeError in the console
  // after every exit.
  if (pageGone) return;
  if (res.unreachable || !res.ok) {
    // The two failures do not read the same. An answer given up on at the deadline
    // is a program that is still up and slow, and the next poll is the way through
    // it. A request that never reached the program, or one it refused, means this
    // page's session is gone - the program quit, or the settings service shut down
    // while the tab was idle - and the way back is to open the page again from the
    // tray.
    if (res.aborted) {
      if (!warnedSlow) {
        warnedSlow = true;
        note("the status request was given up on at " + API_TIMEOUT_MS + "ms: the program has not answered, but it has not quit either");
        toast(t("msg.timeout"), true);
      }
      return;
    }
    if (!warnedStale) {
      warnedStale = true;
      // Said once per page, in the console as well as on screen: the line says
      // which of the two it was.
      note("this page's session is gone: the status request was refused, the program has quit or its settings service has shut down");
      toast(t("msg.stale"), true);
    }
    return;
  }
  warnedStale = false;
  warnedSlow = false;
  if (res.data.status) renderStatus(res.data.status);
  applyAutostart(res.data.autostart);
}

/* ---------- the login self test ---------- */

async function testEntry(index, buttonNode) {
  if (buttonNode) {
    buttonNode.disabled = true;
    buttonNode.textContent = t("acct.testing");
  }
  const res = await api("/api/action", {
    method: "POST",
    body: JSON.stringify({ action: "testLogin", index: index }),
    timeoutMs: portalDeadlineMs(),
  });
  if (buttonNode) {
    buttonNode.disabled = false;
    buttonNode.textContent = t("acct.test");
  }
  if (!res.ok) {
    // Whatever the status was, the refusal says which of the three answers it
    // is; blaming the account was only ever right for one of them.
    toastRefusal(res, "err.noUsableEntry");
    return;
  }
  const card = document.querySelector('.account[data-index="' + index + '"]');
  if (!card) return;
  const box = card.querySelector(".test-result");
  const retCode = res.data.result.retCode || "";
  const message = state.i18n["retcode." + retCode] || res.data.result.message || "";
  const accepted = !!res.data.result.success;
  const alreadyOnline = !!res.data.alreadyOnline;
  const verdict = alreadyOnline
    ? t("acct.testOnline")
    : accepted ? t("acct.testOk") : t("acct.testFail", message);

  box.hidden = false;
  box.className = "test-result " + (accepted || alreadyOnline ? "ok" : "bad");
  box.replaceChildren(el("div", { class: "test-line" },
    el("span", { class: "test-entry", text: entryLabel(index) }),
    el("span", { class: "test-verdict", text: verdict })));
  // Nothing was sent in that case, so there is no reply to show.
  if (!alreadyOnline) {
    box.append(el("details", {},
      el("summary", { text: t("test.raw") + " (" + t("test.retcode") + " " + (retCode === "" ? "-" : retCode) + ")" }),
      el("pre", { text: (res.data.result.raw || "").trim() })));
  }
}

/* ---------- the service type the session is on ---------- */

/* switchService asks the program to sign the session in again with the service
   type picked on the card, which replaces the session the portal holds: the
   portal allows one session per client address. */
async function switchService(card, buttonNode) {
  const select = card.querySelector(".preferred-isp");
  return switchTo(select ? select.value : "", buttonNode);
}

/* switchTo is that request for one service type, whoever asks for it: the card's
   select holds the suffix the reader picked, and the line above the readings
   holds the one the session was meant to be on. A failure is put on screen the
   way every other refusal on this page is - the program's own wording, and the
   portal's ret_code localised - because the session stays where it is and the
   toast is the only sign that nothing moved. */
async function switchTo(isp, buttonNode) {
  if (buttonNode) buttonNode.disabled = true;
  const res = await api("/api/action", {
    method: "POST",
    body: JSON.stringify({ action: "switchService", isp: isp }),
    timeoutMs: portalDeadlineMs(),
  });
  if (buttonNode) buttonNode.disabled = false;
  updateEntryActions();
  if (!res.ok) {
    note("the sign-in as " + operatorName(isp) + " was refused (" + res.status + ")", res.data);
    toastRefusal(res, "err.badRequest");
    return;
  }
  const result = res.data.result || {};
  note("the sign-in as " + operatorName(isp) + " was asked for", {
    moved: !!res.data.moved,
    message: result.message,
  });
  if (!res.data.moved) {
    toast(t("acct.preferred.none"));
  } else if (result.success) {
    toast(t("acct.preferred.moved", operatorName(res.data.isp || "")));
  } else {
    // The portal's reply is localised by its ret_code, the way the login self
    // test localises it.
    const reason = state.i18n["retcode." + (result.retCode || "")] || result.message || "";
    toast(t("acct.preferred.failed", reason), true);
  }
  refreshStatus();
}

/* The way out of a session the portal will not sign in again while it is up: the
   session has to be signed out on the portal's own page, which the program cannot
   do. The address is the one the program is configured with, so it carries nothing. */
async function openPortal() {
  note("asking the program to open the portal page");
  const res = await api("/api/action", { method: "POST", body: JSON.stringify({ action: "openPortal" }) });
  if (res.unreachable) {
    note("the request to open the portal page did not reach the program");
    toast(t("msg.stale"), true);
    return;
  }
  if (!res.ok || !res.data.ok) {
    note("the portal page could not be opened", { status: res.status, error: res.data.error });
    toastRefusal(res, "err.openPortal");
    return;
  }
  note("the portal page was handed to the browser", res.data.url);
}

/* ---------- probes ---------- */

function renderProbes(list) {
  const box = $("probeList");
  box.innerHTML = "";
  list.forEach((value) => box.append(probeRow(value)));
  renumberRows(box, PROBE_KEY);
}

/* The two lists below are one control drawn twice: an address the reader types, and
   the button that takes the row away. What they do not share is the wording, which
   is why each list names its own rows. */
const PROBE_KEY = "field.probes.row";
const CIDR_KEY = "field.campusCIDRs.row";

/* nameRow gives one drawn control the name a screen reader reads out. The card above
   the list names the list, which is a heading the eye reads once and a screen reader
   never meets again, so a row of a list of three otherwise arrives as three fields
   called nothing at all. It is a name and not a label: a label per row would be the
   heading said once per line, and the row has no room for one. The number is the
   row's place in the list, since that is the only thing telling one row from another
   - and the key is the table's, so the name follows the language the page is in. */
function nameRow(node, key, position) {
  node.setAttribute("data-i18n-aria", key);
  node.setAttribute("data-i18n-aria-n", String(position));
  node.setAttribute("aria-label", t(key, position));
  return node;
}

/* renumberRows keeps those names the numbers of the rows. A row is removed one at a
   time, and a two-row list whose second line is still called the third is a list the
   reader cannot follow. */
function renumberRows(box, key) {
  Array.from(box.children).forEach((child, i) => {
    const input = child.querySelector("input");
    if (input) nameRow(input, key, i + 1);
  });
}

/* listRow is one row of either list: the field the reader types in, named after the
   place it holds, and the button that removes the row. */
function listRow(value, key, box) {
  const input = nameRow(el("input", {
    type: "text",
    spellcheck: "false",
    value: value || "",
    oninput: markDirty,
  }), key, box.children.length + 1);
  followField(input);
  const remove = button(t("btn.remove"), "ghost");
  remove.onclick = () => {
    remove.parentElement.remove();
    renumberRows(box, key);
    markDirty();
  };
  return el("div", { class: "probe-row" }, input, remove);
}

function probeRow(value) {
  return listRow(value, PROBE_KEY, $("probeList"));
}

function readProbes() {
  return Array.from($("probeList").querySelectorAll("input"))
    .map((input) => input.value.trim())
    .filter((value) => value !== "");
}

/* ---------- the campus network ranges ---------- */

/* renderCIDRs draws one row per range, the way the probe list draws one per
   address. The two are read as lists for the same reason: a campus network is
   often more than one range, and a single row would make a second range a second
   setting. */
function renderCIDRs(list) {
  const box = $("cidrList");
  box.innerHTML = "";
  list.forEach((value) => box.append(cidrRow(value)));
  renumberRows(box, CIDR_KEY);
}

function cidrRow(value) {
  return listRow(value, CIDR_KEY, $("cidrList"));
}

function readCIDRs() {
  return Array.from($("cidrList").querySelectorAll("input"))
    .map((input) => input.value.trim())
    .filter((value) => value !== "");
}

/* An empty box is a field being retyped, and 0 is a value of its own - no limit at
   all - so a box with nothing in it must not read as 0: what the page was last
   handed is what it means until the reader types a count. */
function readMoveLimit() {
  const n = parseInt($("f-movelimit").value, 10);
  if (!Number.isNaN(n)) return n;
  return (state.config && state.config.preferredMoveLimit) || 0;
}

/* ---------- language ---------- */

/* switchLanguage saves the interface language through the one action that writes
   nothing else, and redraws the page in it.

   It used to go through the save of the whole configuration, which is refused as a
   whole: on a first run - no account in the list yet - the language could not be
   changed at all, so a reader whose page opened in a language they did not read had no
   way of saying so. The action writes the language and nothing else, and the answer
   says what is showing rather than what was asked for, since the page words itself
   from that. */
async function switchLanguage(lang) {
  note("the interface language was asked for", lang);
  const res = await api("/api/action", {
    method: "POST",
    body: JSON.stringify({ action: "setLanguage", lang: lang }),
  });
  if (!res.ok || !res.data.ok) {
    // Nothing moved, so the picker goes back to the language that is showing: a picker
    // left on a value that was refused is a claim about the page that is not true.
    showLanguageSetting();
    toastRefusal(res, "err.badRequest");
    return;
  }
  const setting = res.data.langSetting || lang;
  if (state.config) state.config.language = setting;
  showLanguageSetting();
  note("the interface language was changed", { setting: setting, showing: res.data.lang });

  // The wording itself comes from the bootstrap, which phrases it in the language now
  // showing. One that is refused says nothing about the language - it says this page's
  // session is gone - and that is what the reader is told.
  const shown = await api("/api/bootstrap");
  if (!shown.ok) {
    toastRefusal(shown, "err.badRequest");
    return;
  }
  state.i18n = shown.data.i18n || state.i18n;
  state.operators = shown.data.operators || state.operators;
  applyI18n();
  applyLang(res.data.lang);
  applyAutostart(shown.data.autostart);
  const accounts = collect().accounts;
  const probes = readProbes();
  renderProbes(probes);
  renderAccounts(accounts);
  renderStatus(shown.data.status || state.status);
  fillWizardSelect(state.operators);
  // Nothing but the language was saved, so the unsaved badge is not raised for it: what
  // the rest of the form still needs is said instead, since a save of the whole
  // configuration would be refused until it is fixed.
  revalidate();
  if (pendingFixes()) toast(t("msg.langSavedPendingRest"));
  else toast(t("msg.langSaved"));
}

/* showLanguageSetting puts the picker back on the language the configuration holds, in
   the two places it is offered. */
function showLanguageSetting() {
  const setting = (state.config && state.config.language) || "auto";
  $("f-language").value = setting;
  $("w-language").value = setting;
}

/* pendingFixes is what the language save cannot answer for: a field this page has
   already judged, a save the program refused, and a login list the program would refuse.
   It is what tells "the language moved" apart from "the language moved and the rest still
   needs fixing". */
function pendingFixes() {
  if (Object.keys(state.localErrors).length > 0) return true;
  if (Object.keys(state.errors).length > 0) return true;
  return collect().accounts.length === 0 || unfinishedAccounts();
}

/* unfinishedAccounts reports a card the program would refuse: one with no name, or one
   with no password while none is read from a file and none is stored. They are the
   refusals config.Validate answers a save with, and they are why the language's own answer
   can say that the rest of the form is not done. */
function unfinishedAccounts() {
  const file = $("f-passwordfile").value.trim() !== "";
  return collect().accounts.some((entry) => {
    if (entry.disabled) return false;
    if (entry.username === "") return true;
    return entry.password === "" && !file && !entry.passwordSource;
  });
}

/* ---------- wiring ---------- */

function switchTab(name) {
  // The strip is a tablist: the showing tab carries the selection, and it is the
  // one Tab reaches, since the others are stepped through with the arrow keys.
  document.querySelectorAll(".tab").forEach((tab) => {
    const on = tab.dataset.tab === name;
    tab.classList.toggle("active", on);
    tab.setAttribute("aria-selected", on ? "true" : "false");
    tab.tabIndex = on ? 0 : -1;
  });
  document.querySelectorAll(".panel").forEach((panel) => {
    panel.classList.toggle("active", panel.id === "panel-" + name);
  });
  if (name === "about") loadLogTail();
}

async function loadLogTail() {
  const data = await act("logTail", "err.logUnreadable");
  if (!data) {
    /* Unreadable is not empty. A blank panel reads as a log with nothing in it,
       so the panel says what happened instead. */
    $("logTail").textContent = t("err.logUnreadable");
    return;
  }
  $("logTail").textContent = (data.lines || []).join("\n");
}

function fillWizardSelect(operators) {
  const select = $("w-isp");
  // The list is rebuilt when the wording changes, and a language switch rebuilds it while
  // the wizard may be open: what the reader had already picked is kept, or step 1 would
  // undo step 3.
  const picked = select.value;
  select.innerHTML = "";
  operators.forEach((op) => {
    select.append(el("option", { value: op.Suffix, text: operatorName(op.Suffix) }));
  });
  if (picked !== "") select.value = picked;
}

function wire() {
  const tabs = Array.from(document.querySelectorAll(".tab"));
  tabs.forEach((tab, index) => {
    tab.addEventListener("click", () => switchTab(tab.dataset.tab));
    // Left and right step through the strip and show what they land on; the ends
    // wrap, so the strip is one loop.
    tab.addEventListener("keydown", (event) => {
      const step = event.key === "ArrowRight" ? 1
        : event.key === "ArrowLeft" ? -1 : 0;
      // Home and End are the two ends of the strip, which is what the two keys
      // mean to a reader who is stepping through a row of tabs.
      const next = step
        ? tabs[(index + step + tabs.length) % tabs.length]
        : event.key === "Home" ? tabs[0]
        : event.key === "End" ? tabs[tabs.length - 1] : null;
      if (!next) return;
      event.preventDefault();
      switchTab(next.dataset.tab);
      next.focus();
    });
  });

  ["f-interval", "f-timeout", "f-portal", "f-eportal", "f-prefix",
    "f-jsversion", "f-passwordfile"]
    .forEach((id) => $(id).addEventListener("input", markDirty));
  // The two counts of the campus gate were not marked as changes at all, so editing one
  // left the unsaved badge down and the reload guard unaware of it.
  ["f-offcampus", "f-movelimit"].forEach((id) => $(id).addEventListener("input", markDirty));

  // The fields whose value the program would refuse are checked on the way out of them,
  // and the save button is greyed while one of them is wrong.
  ["f-interval", "f-timeout", "f-offcampus", "f-movelimit", "f-portal", "f-eportal"]
    .forEach((id) => followField($(id)));

  ["f-remember", "f-autologin", "f-internet", "f-verbose", "f-preferred"]
    .forEach((id) => $(id).addEventListener("change", markDirty));

  $("f-language").addEventListener("change", () => switchLanguage($("f-language").value));

  $("f-autostart").addEventListener("change", async () => {
    const box = $("f-autostart");
    const res = await api("/api/action", {
      method: "POST",
      body: JSON.stringify({ action: "autostart", value: box.checked }),
    });
    /* The box is drawn from what the entry says afterwards, whether the click went
       through or not: a refusal is said in the toast, and not by the box claiming a
       value the entry does not hold. A reply that carries no state never reached the
       program, so the box goes back to asserting nothing. */
    const answer = res.data || {};
    applyAutostart(answer.autostart);
    if (!res.ok || !answer.ok) {
      // The program answers a write it could not make with err.autostartFailed,
      // and carries the entry as it stands now so the box can be drawn from it.
      toastRefusal(res, "err.autostartFailed");
      return;
    }
    toast(t("msg.autostart"));
  });

  $("btnAddProbe").addEventListener("click", () => {
    // The new row is the last one, and the name it is given where it is drawn says
    // so; the list is numbered again anyway, since that name is the row's place and
    // nothing else.
    $("probeList").append(probeRow(""));
    renumberRows($("probeList"), PROBE_KEY);
    markDirty();
  });

  $("btnAddCidr").addEventListener("click", () => {
    $("cidrList").append(cidrRow(""));
    renumberRows($("cidrList"), CIDR_KEY);
    markDirty();
  });

  $("btnAddAccount").addEventListener("click", addAccount);
  $("btnSave").addEventListener("click", submit);

  $("btnCheck").addEventListener("click", async () => {
    // A check this program never took is not one it ran: the "requested" line
    // would be the only sign, and it would be a lie.
    if (!await act("check", "err.badRequest")) return;
    toast(t("tray.checkRequested"));
    setTimeout(refreshStatus, 1200);
  });

  $("btnTestFirst").addEventListener("click", (event) => testEntry(0, event.currentTarget));

  /* The way back from a fallback: the button asks for the service type the line
     in front of it names. A failure is said in the toast rather than being left to
     the next poll, which would show a session that did not move without saying
     why. */
  $("btnRetryPreferred").addEventListener("click", (event) => {
    const button = event.currentTarget;
    // Nothing is asked for until the line has named a service type: the button is
    // hidden until then, and a guess would sign the session in on a service type
    // nobody picked - the campus network, being the empty suffix, is the wrong guess
    // to make on a session the portal would then hold.
    if (typeof button.dataset.isp !== "string") {
      note("the retry button was pressed before the line named a service type, asking for nothing");
      return;
    }
    switchTo(button.dataset.isp, button);
  });

  $("btnReload").addEventListener("click", async () => {
    // The reload throws away whatever is in the form, so a reader with unsaved
    // edits is asked first, and told afterwards what became of them.
    if (state.dirty && !await confirmDialog(t("msg.confirmReload"))) return;
    const res = await api("/api/action", { method: "POST", body: JSON.stringify({ action: "reload" }) });
    if (res.ok && res.data.config) {
      state.errors = {};
      state.dirty = false;
      applyConfig(res.data.config);
      $("dirtyBadge").hidden = true;
      toast(t("msg.reloaded"));
      refreshStatus();
      return;
    }
    // The form is left as it was, so this refusal is the only sign the reader
    // gets that nothing moved: the reload used to say nothing at all here.
    note("the reload was refused", { status: res.status, error: res.data.error });
    toastRefusal(res, "err.loadFailed");
  });

  $("btnOpenConfig").addEventListener("click", () => {
    // The desktop takes the file or it does not, and nothing on the page moves
    // either way: a refusal is the only sign the button did nothing.
    act("openConfig", "err.openConfig");
  });
  $("btnOpenLog").addEventListener("click", () => {
    act("openLog", "err.openLog");
  });

  $("btnQuit").addEventListener("click", async () => {
    if (!await confirmDialog(t("msg.confirmQuit"))) return;
    const res = await api("/api/action", { method: "POST", body: JSON.stringify({ action: "quit" }) });
    /* The page may only say the program has quit when the program said so: a
       session that is gone, or a service that is no longer listening, leaves the
       tray running and this page claiming the opposite. */
    if (!res.ok || !res.data.ok) {
      note("the exit request was refused", { status: res.status, error: res.data.error });
      toastRefusal(res, "dlg.quitFailed");
      return;
    }
    // The page is replaced by that one line, so nothing is left to write a reading
    // into: the poll is stopped here, and refreshStatus reads the flag for the replies
    // that are already on their way.
    pageGone = true;
    clearInterval(pollTimer);
    pollTimer = null;
    document.body.replaceChildren(el("p", { class: "gone", text: t("msg.quitDone") }));
  });

  $("confirmYes").addEventListener("click", () => closeConfirm(true));
  $("confirmNo").addEventListener("click", () => closeConfirm(false));
  $("confirm").addEventListener("click", (event) => {
    if (event.target === $("confirm")) closeConfirm(false);
  });
  document.addEventListener("keydown", (event) => {
    if (event.key !== "Escape") return;
    // The confirm box lies over the wizard, which lies over the page: Escape
    // closes the one on top.
    if (!$("confirm").hidden) {
      closeConfirm(false);
      return;
    }
    if (!$("wizard").hidden) {
      closeWizard();
      note("the wizard was closed with Escape; the settings page behind it is the way in");
    }
  });

  wireAccounts();

  $("w-language").addEventListener("change", () => switchLanguage($("w-language").value));
  $("btnWizardFinish").addEventListener("click", async () => {
    const username = $("w-username").value.trim();
    if (!username) {
      const slot = document.querySelector('[data-error="wizard"]');
      slot.textContent = t("err.accountRequired");
      note("the wizard was submitted with no account name");
      return;
    }
    const accounts = collect().accounts;
    accounts[0] = {
      username: username,
      password: $("w-password").value,
      isps: [$("w-isp").value],
      disabled: false,
    };
    // What is saved is the list the cards hold, so the account the wizard is about
    // has to be a card first: on a first run the list is empty, and a request built
    // from it would carry no account. The card keeps the password it is given.
    redraw(accounts);
    note("the wizard's account was put in the list as card 1, saving it");
    // submit hides the wizard once the server has taken the configuration, and
    // shows the refusal inside it when it has not.
    await submit();
  });

  $("btnWizardSkip").addEventListener("click", () => {
    closeWizard();
    note("the wizard was skipped; the settings page behind it is the way in");
  });

  window.addEventListener("beforeunload", (event) => {
    if (state.dirty) {
      event.preventDefault();
      event.returnValue = "";
    }
  });
}

/* The cards are rebuilt whenever the list changes, so their controls are wired
   once, on the list itself, and read the card they were clicked in. */
function wireAccounts() {
  const list = $("accountList");
  const indexOf = (node) => Number(node.closest(".account").dataset.index);

  list.addEventListener("click", (event) => {
    const target = event.target.closest("[data-act]");
    if (!target) return;
    const card = target.closest(".account");
    const index = indexOf(target);
    switch (target.dataset.act) {
      case "expand": {
        const body = card.querySelector(".account-body");
        setCardOpen(card, body.hidden);
        break;
      }
      case "up": moveAccount(index, -1); break;
      case "down": moveAccount(index, 1); break;
      case "remove": removeAccount(index); break;
      case "test": testEntry(index, target); break;
      case "switchService": switchService(card, target); break;
      case "openPortal": openPortal(); break;
      case "unservice":
        target.closest(".chip").remove();
        refreshPicker(card);
        markDirty();
        break;
      case "show": {
        const input = card.querySelector('[data-field="password"]');
        input.type = input.type === "password" ? "text" : "password";
        target.textContent = input.type === "password" ? t("field.show") : t("field.hide");
        break;
      }
    }
  });

  list.addEventListener("change", (event) => {
    const enabled = event.target.closest('[data-field="enabled"]');
    if (enabled) {
      // The badge marks an entry as out of the running, so it follows the switch
      // instead of waiting for a save.
      const off = enabled.closest(".account").querySelector(".badge.off");
      if (off) off.hidden = enabled.checked;
      return;
    }
    const picker = event.target.closest('[data-act="service-picker"]');
    if (!picker) return;
    const card = picker.closest(".account");
    const value = picker.value;
    if (value === "__add") return;
    if (value === "__custom") {
      const input = card.querySelector('[data-act="custom"]');
      input.hidden = false;
      input.focus();
      picker.value = "__add";
      return;
    }
    addService(card, value);
    refreshPicker(card);
  });

  // Only the grip starts a card drag, because a card draggable everywhere would be
  // dragged out of the middle of a password selection. A chip is draggable itself.
  let dragging = null;
  let draggingChip = null;

  list.addEventListener("mousedown", (event) => {
    const card = event.target.closest(".account");
    if (card) card.draggable = !!event.target.closest(".grip");
  });

  list.addEventListener("dragstart", (event) => {
    const chipNode = event.target.closest(".chip");
    if (chipNode) {
      draggingChip = chipNode;
      chipNode.classList.add("dragging");
      event.dataTransfer.effectAllowed = "move";
      event.dataTransfer.setData("text/plain", chipNode.dataset.suffix);
      return;
    }
    const card = event.target.closest(".account");
    if (!card || !card.draggable) return;
    dragging = card;
    card.classList.add("dragging");
    event.dataTransfer.effectAllowed = "move";
    event.dataTransfer.setData("text/plain", card.dataset.index);
  });

  list.addEventListener("dragover", (event) => {
    if (draggingChip) {
      event.preventDefault();
      const over = event.target.closest(".chip");
      if (!over || over === draggingChip) return;
      const box = draggingChip.parentElement;
      // A service type belongs to one account, so a chip dragged over another
      // account's chip has nowhere to go: asking for it would throw.
      if (over.parentElement !== box) return;
      const rect = over.getBoundingClientRect();
      const after = event.clientX > rect.left + rect.width / 2;
      box.insertBefore(draggingChip, after ? over.nextSibling : over);
      return;
    }
    if (!dragging) return;
    event.preventDefault();
    const over = event.target.closest(".account");
    if (!over || over === dragging) return;
    const rect = over.getBoundingClientRect();
    const after = event.clientY > rect.top + rect.height / 2;
    list.insertBefore(dragging, after ? over.nextSibling : over);
    renumber();
  });

  list.addEventListener("drop", (event) => event.preventDefault());

  list.addEventListener("dragend", () => {
    if (draggingChip) {
      draggingChip.classList.remove("dragging");
      draggingChip = null;
      markDirty();
      return;
    }
    if (!dragging) return;
    dragging.classList.remove("dragging");
    dragging.draggable = false;
    dragging = null;
    // The cards moved as the pointer crossed them, so the DOM has the order.
    state.status = Object.assign({}, state.status, { entryIndex: -1, skipped: [] });
    const dropped = collect().accounts;
    note("the list was dropped in this order", accountsBrief(dropped));
    redraw(dropped);
  });

  // The arrow keys move what has the focus: a chip within its account, a card
  // within the list.
  list.addEventListener("keydown", (event) => {
    if (!event.altKey) return;

    const chipNode = event.target.closest(".chip");
    if (chipNode) {
      const sibling = event.key === "ArrowLeft" ? chipNode.previousElementSibling
        : event.key === "ArrowRight" ? chipNode.nextElementSibling
          : null;
      if (!sibling) return;
      event.preventDefault();
      const box = chipNode.parentElement;
      if (event.key === "ArrowLeft") box.insertBefore(chipNode, sibling);
      else box.insertBefore(sibling, chipNode);
      chipNode.focus();
      markDirty();
      return;
    }

    const card = event.target.closest(".account");
    if (!card) return;
    const index = Number(card.dataset.index);
    if (event.key === "ArrowUp") {
      event.preventDefault();
      moveAccount(index, -1);
    } else if (event.key === "ArrowDown") {
      event.preventDefault();
      moveAccount(index, 1);
    }
  });
}

async function boot() {
  // Before the first request, and before anything on the page is drawn: the token
  // in the address has done its one job.
  dropTokenFromAddress();
  const res = await api("/api/bootstrap");
  if (!res.ok) {
    note("the page cannot be used: the bootstrap was refused (" + res.status + "), the session is gone");
    document.body.replaceChildren(el("p", {
      class: "gone",
      text: bootFailedText(),
    }));
    return;
  }
  const data = res.data;
  state.i18n = data.i18n || {};
  state.operators = data.operators || [];
  state.configured = !!data.configured;

  applyI18n();
  applyLang(data.lang);
  applyAutostart(data.autostart);
  fillWizardSelect(state.operators);
  applyConfig(data.config || {});
  renderStatus(data.status || {});

  // What this copy is, written once: the head of the page carries the title of the
  // section and no version, so the only two nodes here are the rows About draws.
  $("abVersion").textContent = data.version;
  $("abPlatform").textContent = data.platform;
  $("abRepo").textContent = data.repo;
  $("abRepo").href = data.repo;
  $("abConfigPath").textContent = (data.paths || {}).config || "-";
  $("abLogPath").textContent = (data.paths || {}).log || "-";
  $("w-language").value = data.config ? (data.config.language || "auto") : "auto";

  wire();
  wireUpdateButton();
  // A page nobody has changed has nothing to save, so the bar that saves it is not
  // drawn: this is the state it starts in, before any field has been touched.
  syncActionbar();
  if (!state.configured) openWizard();
  note("the page is ready", {
    version: data.version,
    configured: state.configured,
    accounts: (data.config && data.config.accounts ? data.config.accounts.length : 0),
    wizard: !state.configured,
    language: data.config ? data.config.language : "",
  });

  watchVisibility();
  startPoll();
}

boot();
