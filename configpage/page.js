"use strict";
// The page of  nlink config. All it knows comes from the program that serves it.

const words = {
  ja: {
    help: "ヘルプ", helpBack: "設定に戻る", helpCommands: "よく使うコマンド",
    helpCommandsNote: "ターミナルで実行します。NAME は、登録済みのマシンの表示名に置き換えてください。",
    helpTrouble: "困ったときは", helpMore: "すべてのコマンドは、ターミナルで nlink help all を実行すると表示されます。",
    login: "ログインに進む", logout: "ログアウト", logoutSure: "もう一度押すとログアウトします", check: "接続を確認", stop: "キャンセル",
    loggedIn: "ログイン済み", notLoggedIn: "未ログイン", ownRelay: "独自の中継サーバーを使用中",
    loginNote: "Google または Apple アカウントでログインします。完了すると、この画面に戻ります。",
    loginFailed: "ログインに失敗しました。",
    machines: "登録済みのマシン", none: "登録されているマシンはありません。",
    add: "マシンの追加", addNote: "SSH でログインできる Linux マシンを、接続先に追加します。追加するときだけ、この PC と同じネットワーク上にある必要があります。ユーザー名は、SSH の設定ファイルにあれば省略できます。",
    user: "マシンのユーザー名", host: "マシンの IP アドレスまたはホスト名", name: "表示名（省略可）", more: "詳細設定", port: "SSH ポート",
    switch: "マシン側で nlink open を実行したときだけ、一定時間接続を許可する",
    newKey: "パスフレーズの設定",
    newKeyNote: "この PC 用の SSH 鍵を作成し、パスフレーズで保護します。省略もできますが、その場合、この PC を使える人は誰でもすべてのマシンに接続できます。",
    pass: "パスフレーズ", pass2: "パスフレーズ（確認）", passDiffer: "パスフレーズが一致しません。",
    addButton: "追加",
    connecting: "マシンに接続しています…", installing: "nlink をインストールしています…", checking: "中継サーバー経由の接続を確認しています…",
    hostText: "このマシンには初めて接続します。フィンガープリントを確認してください。",
    hostHint: "マシン側で次のコマンドを実行し、表示が一致することを確認してください。\nssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub",
    hostYes: "確認して続行",
    passwordText: "マシンのパスワード", keyText: "この PC の SSH 鍵のパスフレーズ",
    secretHint: "SSH 接続にのみ使用し、保存しません。", wrong: "認証に失敗しました。もう一度入力してください。", send: "続行",
    added: "{0} を追加しました。ターミナルで次のコマンドを実行すると接続できます。", stopped: "キャンセルしました。", failed: "追加に失敗しました。",
    copy: "コピー", copied: "コピーしました", yes: "接続可能", no: "応答なし", checkingOne: "確認中…",
    guest: "招待されたマシン（有効期限: {0}）", notHere: "この PC からは未設定です。マシンと同じネットワークで追加してください。",
    notInAccount: "アカウント未登録", other: "アカウントでの表示名: {0}",
    usage: "今月の使用量: {0} / {1}", usageNoLimit: "今月の使用量: {0}", over: "上限に達しました。中継サーバー経由の接続は約 20 MB で切断されます。",
    bad_user: "ユーザー名の形式が正しくありません。", bad_host: "アドレスまたはポート番号の形式が正しくありません。",
    bad_name: "表示名に使用できるのは a-z、0-9、「.」「_」「-」です。nlink のコマンドと同じ名前は使用できません。",
    bad_busy: "別のマシンを追加中です。", bad_nossh: "この PC に SSH クライアントがインストールされていません。",
    bad_oldssh: "この PC の SSH クライアントは古いため、この画面からは追加できません。ターミナルで次のコマンドを実行してください。",
    closed: "nlink config は終了しました。再度使用するには、ターミナルで nlink config を実行してください。",
    elsewhere: "この画面を開くには、ターミナルで nlink config を実行してください。",
  },
  en: {
    help: "Help", helpBack: "Back to settings", helpCommands: "Common commands",
    helpCommandsNote: "Run these in a terminal. Replace NAME with the name of a machine you added.",
    helpTrouble: "Troubleshooting", helpMore: "Run nlink help all in a terminal to see every command.",
    login: "Continue to login", logout: "Log out", logoutSure: "Press again to log out", check: "Check connections", stop: "Cancel",
    loggedIn: "Logged in", notLoggedIn: "Not logged in", ownRelay: "Using your own relay server",
    loginNote: "Log in with a Google or Apple account. You return to this page when it is done.",
    loginFailed: "Login failed.",
    machines: "Machines", none: "No machines yet.",
    add: "Add a machine", addNote: "Add a Linux machine that accepts SSH logins. It must be on the same network as this computer, but only while you add it. You can leave out the user name if it is in your SSH config file.",
    user: "User name on the machine", host: "IP address or host name", name: "Name (optional)", more: "Advanced", port: "SSH port",
    switch: "Allow connections only for a limited time after nlink open is run on the machine",
    newKey: "Set a passphrase",
    newKeyNote: "An SSH key is created for this computer and protected with the passphrase. You can leave it empty, but then anyone who can use this computer can connect to all your machines.",
    pass: "Passphrase", pass2: "Confirm passphrase", passDiffer: "The passphrases do not match.",
    addButton: "Add",
    connecting: "Connecting to the machine…", installing: "Installing nlink…", checking: "Checking the connection through the relay…",
    hostText: "This is the first connection to this machine. Verify its fingerprint.",
    hostHint: "Run this command on the machine and make sure the output matches:\nssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub",
    hostYes: "Verified, continue",
    passwordText: "Password for the machine", keyText: "Passphrase of this computer's SSH key",
    secretHint: "Used only for the SSH connection, and not saved.", wrong: "Authentication failed. Please try again.", send: "Continue",
    added: "{0} was added. Run this command in a terminal to connect:", stopped: "Cancelled.", failed: "The machine could not be added.",
    copy: "Copy", copied: "Copied", yes: "Available", no: "No response", checkingOne: "Checking…",
    guest: "Shared with you (until {0})", notHere: "Not set up on this computer. Add it on the machine's own network.",
    notInAccount: "Not in your account", other: "Name in your account: {0}",
    usage: "Used this month: {0} / {1}", usageNoLimit: "Used this month: {0}", over: "The limit is reached. Connections through the relay end after about 20 MB.",
    bad_user: "Invalid user name.", bad_host: "Invalid address or port.",
    bad_name: "A name can contain a-z, 0-9, \".\", \"_\" and \"-\", and cannot be an nlink command.",
    bad_busy: "Another machine is being added.", bad_nossh: "No SSH client is installed on this computer.",
    bad_oldssh: "The SSH client on this computer is too old for this page. Run this command in a terminal:",
    closed: "nlink config has ended. Run nlink config in a terminal to open it again.",
    elsewhere: "Run nlink config in a terminal to open this page.",
  },
};
// Commands, and questions with their answers.
const help = {
  ja: {
    commands: [
      ["nlink NAME", "マシンにログインする。切断するには exit を実行する"],
      ["nlink NAME COMMAND", "マシンでコマンドを 1 つ実行する"],
      ["nlink NAME --keep", "接続が切れても続くシェルにログインする（マシンに berthd が必要）"],
      ["nlink list", "マシンの一覧を表示する"],
      ["nlink invite NAME --name GUEST --for 7d", "ほかの人を招待する。相手に送る 1 行が表示される"],
      ["nlink guests NAME", "招待した人の一覧を表示する"],
      ["nlink forget NAME", "マシンの登録を外す。接続中の場合は切断される"],
      ["nlink pcs", "アカウントに登録されている PC の一覧を表示する"],
    ],
    answers: [
      ["マシンが「応答なし」になる", "マシンの電源とインターネット接続を確認してください。nlink open で受け付けるように設定したマシンは、マシン側で nlink open を実行するまで接続できません。"],
      ["マシンを追加できない", "同じネットワークに接続し、この PC のターミナルで「ssh ユーザー名@アドレス」を実行してログインできるか確認してください。ログインできない場合は、マシンの SSH サーバーが動作しているか確認してください。Ubuntu では sudo apt install openssh-server でインストールできます。"],
      ["「この PC からは未設定です」と表示される", "別の PC で追加したマシンです。この PC からも接続するには、マシンと同じネットワークで、この画面からもう一度追加してください。"],
      ["マシンの IP アドレスがわからない", "マシン側で hostname -I を実行すると表示されます。"],
      ["マシンや PC の IP アドレスが変わった", "設定は不要です。IP アドレスは追加するときにだけ使用します。"],
    ],
  },
  en: {
    commands: [
      ["nlink NAME", "Log in to a machine. Run exit to disconnect"],
      ["nlink NAME COMMAND", "Run one command on a machine"],
      ["nlink NAME --keep", "Log in to a shell that goes on when the connection is cut (needs berthd on the machine)"],
      ["nlink list", "List your machines"],
      ["nlink invite NAME --name GUEST --for 7d", "Invite someone. It prints one line to send to them"],
      ["nlink guests NAME", "List who was invited"],
      ["nlink forget NAME", "Remove a machine, and cut its connections"],
      ["nlink pcs", "List the computers of your account"],
    ],
    answers: [
      ["A machine shows \"No response\"", "Check that it is on and connected to the internet. A machine set to be opened with nlink open accepts no connections until that is run on it."],
      ["A machine cannot be added", "Join the same network and check that you can log in with \"ssh USER@ADDRESS\" in a terminal on this computer. If not, check that the machine's SSH server is running. On Ubuntu, sudo apt install openssh-server installs it."],
      ["\"Not set up on this computer\" is shown", "The machine was added on another computer. To connect from this one too, add it again on this page, on the same network as the machine."],
      ["The machine's IP address is not known", "Run hostname -I on the machine to see it."],
      ["The IP address of a machine or a computer changed", "There is nothing to set. The address is used only while a machine is added."],
    ],
  },
};
// A choice is kept in a cookie: the page has another port each time, and only cookies are shared between ports.
const chosen = /(?:^|; )nlink-lang=(ja|en)/.exec(document.cookie);
let lang = chosen ? chosen[1] : (navigator.language || "").toLowerCase().startsWith("ja") ? "ja" : "en";
const t = (key, ...fill) => fill.reduce((s, v, i) => s.replace("{" + i + "}", v), words[lang][key]);
const $ = (id) => document.getElementById(id);
const show = (id, on) => { $(id).hidden = !on; };
const put = (id, text) => { if ($(id).textContent !== text) $(id).textContent = text; show(id, text !== ""); };

function speak() {
  document.documentElement.lang = lang;
  for (const e of document.querySelectorAll("[data-t]")) e.textContent = t(e.dataset.t);
  for (const e of document.querySelectorAll("[data-lang]")) e.setAttribute("aria-pressed", String(e.dataset.lang === lang));
}
speak();

$("lang").onclick = async (event) => {
  const to = event.target.dataset.lang;
  if (!to || to === lang) return;
  lang = to;
  document.cookie = "nlink-lang=" + lang + "; max-age=31536000; path=/; samesite=strict";
  sure = 0;
  speak();
  fillHelp();
  $("helpButton").textContent = t(helping ? "helpBack" : "help");
  put("formError", "");
  redraw = true;
  await refresh();
  redraw = false;
  if (state.loggedIn || state.ownRelay) account();
};

let key = sessionStorage.getItem("key") || "";

class Refused extends Error {
  constructor(code, text) { super(text); this.code = code; }
}

async function api(path, body = {}) {
  const res = await fetch("/api/" + path, {
    method: "POST", headers: { "Content-Type": "application/json", "Accept-Language": lang, "X-Nlink-Key": key }, body: JSON.stringify(body),
  });
  if (res.status === 403) throw new Refused("closed", "");
  const got = await res.json();
  if (!res.ok) throw new Refused(got.code, got.error);
  return got;
}

function end(word) {
  ended = true;
  clearInterval(timer);
  for (const id of ["all", "help", "helpButton", "lang"]) show(id, false);
  put("gone", t(word));
}

function command(text) {
  const box = document.createElement("span");
  box.className = "command";
  const code = document.createElement("code");
  code.textContent = text;
  const button = document.createElement("button");
  button.type = "button";
  button.textContent = t("copy");
  button.onclick = async () => {
    try {
      await navigator.clipboard.writeText(text);
      button.textContent = t("copied");
      setTimeout(() => { button.textContent = t("copy"); }, 1500);
    } catch { getSelection().selectAllChildren(code); }
  };
  box.append(code, button);
  return box;
}

function fillHelp() {
  $("helpList").replaceChildren();
  $("helpAnswers").replaceChildren();
  for (const [text, what] of help[lang].commands) {
    const li = document.createElement("li");
    const about = document.createElement("div");
    about.className = "what";
    about.textContent = what;
    li.append(about, command(text));
    $("helpList").append(li);
  }
  for (const [question, text] of help[lang].answers) {
    const dt = document.createElement("dt");
    dt.textContent = question;
    const dd = document.createElement("dd");
    dd.textContent = text;
    $("helpAnswers").append(dt, dd);
  }
}

let helping = false;
$("helpButton").onclick = () => {
  helping = !helping;
  show("help", helping);
  show("all", !helping);
  $("helpButton").textContent = t(helping ? "helpBack" : "help");
  $("helpButton").setAttribute("aria-expanded", helping);
  scrollTo(0, 0);
};

const size = (b) => b < 1e9 ? (b / 1e6).toFixed(1) + " MB" : (b / 1e9).toFixed(1) + " GB";

function note(m, own) {
  if (m.guest) return t("guest", m.guest);
  if (!m.enter) return t("notHere");
  if (!m.account) return own ? "" : t("notInAccount");
  return m.account !== m.name ? t("other", m.account) : "";
}

let state = {}, timer = 0, ended = false;
let redraw = false; // in the other language

async function account() {
  put("accountError", "");
  let got;
  try {
    got = await api("account");
  } catch (e) {
    if (e.code !== "closed") put("accountError", e.message);
    return;
  }
  const list = $("machines");
  list.replaceChildren();
  for (const m of got.machines) {
    const li = document.createElement("li");
    const what = document.createElement("div");
    what.className = "what";
    const name = document.createElement("strong");
    name.textContent = m.name;
    const more = document.createElement("div");
    more.className = "muted";
    more.textContent = note(m, state.ownRelay);
    const reach = document.createElement("span");
    reach.className = "reach";
    what.append(name, more);
    li.append(what, reach);
    if (m.enter) {
      li.dataset.name = m.name;
      li.append(command("nlink " + m.name));
    }
    list.append(li);
  }
  show("none", got.machines.length === 0);
  show("check", got.machines.some((m) => m.enter));
  const u = got.usage;
  let text = "";
  if (u) {
    text = u.limit === null ? t("usageNoLimit", size(u.used)) : t("usage", size(u.used), size(u.limit));
    if (u.limit !== null && u.used > u.limit) text += " " + t("over");
  }
  put("usage", text);
}

$("check").onclick = async () => {
  $("check").disabled = true;
  await Promise.all([...document.querySelectorAll("#machines li[data-name]")].map(async (li) => {
    const reach = li.querySelector(".reach");
    reach.textContent = t("checkingOne");
    try {
      const got = await api("check", { name: li.dataset.name });
      reach.textContent = t(got.reached ? "yes" : "no");
      reach.title = got.error || "";
    } catch (e) { reach.textContent = e.message; }
  }));
  $("check").disabled = false;
};

$("login").onclick = async () => {
  $("login").disabled = true;
  try {
    location.href = (await api("login")).url;
  } catch (e) {
    put("loginError", t("loginFailed") + "\n" + e.message);
  }
  $("login").disabled = false;
};

let sure = 0;
$("logout").onclick = async () => {
  if (Date.now() > sure) {
    sure = Date.now() + 4000;
    $("logout").textContent = t("logoutSure");
    setTimeout(() => { $("logout").textContent = t("logout"); }, 4000);
    return;
  }
  sure = 0;
  try { await api("logout"); } catch (e) { put("loginError", e.message); }
  refresh();
};

$("form").onsubmit = async (event) => {
  event.preventDefault();
  const f = $("form").elements;
  put("formError", "");
  if (!state.hasKey && f.pass.value !== f.pass2.value) {
    put("formError", t("passDiffer"));
    return;
  }
  const what = {
    user: f.user.value.trim(), host: f.host.value.trim(), name: f.name.value.trim(),
    port: Number(f.port.value) || 22, switch: f.switch.checked, pass: state.hasKey ? "" : f.pass.value,
  };
  try {
    await api("add", what);
    f.pass.value = f.pass2.value = "";
    show("outcome", false);
  } catch (e) {
    put("formError", words[lang]["bad_" + e.code] || e.message);
    if (e.code === "oldssh") {
      const parts = ["nlink add " + (what.user && what.user + "@") + what.host];
      if (what.name) parts.push("--name " + what.name);
      if (what.port !== 22) parts.push("-p " + what.port);
      if (what.switch) parts.push("--switch");
      $("formError").append(document.createElement("br"), command(parts.join(" ")));
    }
  }
  refresh();
};

$("question").onsubmit = async (event) => {
  event.preventDefault();
  const q = state.job && state.job.question;
  if (!q) return;
  const answer = q.kind === "host" ? "yes" : $("qAnswer").value;
  $("qAnswer").value = "";
  try { await api("answer", { id: q.id, answer }); } catch { /* it is over; the next refresh shows so */ }
  refresh();
};

$("stop").onclick = async () => {
  try { await api("stop"); } catch { /* as above */ }
  refresh();
};
let asked = 0, outcomeOf = 0, wasDone = true, wasLogged = null;

function drawJob(j) {
  const running = Boolean(j) && !j.done;
  show("job", running);
  show("form", !running);
  if (!j) return;
  if (j.done) {
    drawOutcome(j);
    return;
  }
  show("outcome", false);
  const q = j.question;
  show("question", Boolean(q));
  show("qYes", Boolean(q));
  if (q && (q.id !== asked || redraw)) {
    if (q.id !== asked) $("qAnswer").value = "";
    asked = q.id;
    const host = q.kind === "host";
    const forKey = /passphrase/i.test(q.text);
    const password = /password/i.test(q.text);
    $("qText").textContent = host ? t("hostText") : forKey ? t("keyText") : password ? t("passwordText") : q.text;
    put("qPrint", host ? q.fingerprint || q.text : "");
    $("qHint").textContent = host ? t("hostHint") : q.again ? t("wrong") : t("secretHint");
    $("qHint").className = q.again ? "error" : "muted";
    $("qHint").style.whiteSpace = "pre-wrap";
    show("qAnswer", !host);
    $("qAnswer").setAttribute("aria-label", $("qText").textContent);
    $("qYes").textContent = host ? t("hostYes") : t("send");
    if (!host) $("qAnswer").focus();
  }
  put("step", q ? "" : t(j.step));
}

// drawOutcome says once how it ended, above the form. After a failure the form still holds what was typed.
function drawOutcome(j) {
  const again = outcomeOf === j.id;
  if (again && (!redraw || $("outcome").hidden)) return;
  outcomeOf = j.id;
  const failed = Boolean(j.error);
  $("outcomeText").textContent = !failed ? t("added", j.name) : j.error === "stopped" ? t("stopped") : t("failed");
  $("outcome").className = failed ? "outcome bad" : "outcome";
  $("result").replaceChildren();
  put("jobError", failed && j.error !== "stopped" ? j.error : "");
  if (!failed) {
    $("result").append(command("nlink " + j.name));
    if (j.note) {
      const p = document.createElement("p");
      p.textContent = j.note;
      $("result").append(p);
    }
    if (!again) $("form").reset();
  }
  show("outcome", true);
}

function draw() {
  const s = state;
  const ready = s.loggedIn || s.ownRelay;
  $("pc").textContent = s.pc;
  $("who").textContent = t(s.loggedIn ? "loggedIn" : s.ownRelay ? "ownRelay" : "notLoggedIn");
  show("login", !s.loggedIn);
  show("loginNote", !s.loggedIn);
  show("logout", s.loggedIn);
  put("loginError", s.loginError ? t("loginFailed") + "\n" + s.loginError : "");
  show("machinesPart", ready);
  show("addPart", ready);
  show("newKey", !s.hasKey);
  drawJob(s.job);
  const done = !s.job || s.job.done;
  if (ready && (wasLogged !== ready || (done && !wasDone))) account();
  if (!ready) put("usage", "");
  wasLogged = ready;
  wasDone = done;
}

let missed = 0;
async function refresh() {
  try {
    state = await api("state");
    missed = 0;
    put("gone", "");
    show("all", !helping);
    show("helpButton", true);
    draw();
  } catch (e) {
    if (e.code === "closed") end("elsewhere");
    else if (e instanceof Refused) put("gone", e.message);
    else if (++missed > 2) end("closed");
  }
}

async function start() {
  fillHelp();
  const once = location.hash.slice(1);
  if (once) {
    history.replaceState(null, "", "/");
    const res = await fetch("/api/open", { method: "POST", body: JSON.stringify({ once }) });
    if (res.ok) {
      key = (await res.json()).key;
      sessionStorage.setItem("key", key);
    }
  }
  await refresh();
  if (!ended) timer = setInterval(refresh, 1000);
}
start();
