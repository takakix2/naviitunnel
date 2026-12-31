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
    add: "マシンの追加", byCode: "コードで追加", bySSH: "SSH で追加",
    note_code: "追加するマシンで 1 行のコマンドを実行して登録します。Windows、Mac、Linux に対応しています。ユーザー名や IP アドレスは不要です。",
    note_ssh: "SSH でログインできる Linux マシンや Mac を、接続先に追加します。追加するときだけ、この PC と同じネットワーク上にある必要があります。ユーザー名は、SSH の設定ファイルにあれば省略できます。",
    user: "マシンのユーザー名", host: "マシンの IP アドレスまたはホスト名", name: "表示名（省略可）", more: "詳細設定", port: "SSH ポート",
    switch: "マシン側で nlink open を実行したときだけ、一定時間接続を許可する（Linux のみ）",
    newKey: "パスフレーズの設定",
    newKeyNote: "この PC 用の SSH 鍵を作成し、パスフレーズで保護します。省略もできますが、その場合、この PC を使える人は誰でもすべてのマシンに接続できます。",
    pass: "パスフレーズ", pass2: "パスフレーズ（確認）", passDiffer: "パスフレーズが一致しません。",
    button_code: "コマンドを表示", button_ssh: "追加",
    waiting: "追加するマシンで、次のコマンドを 10 分以内に実行してください。コードは 1 回だけ使用できます。", registering: "登録しています…",
    for_windows: "Windows", for_unix: "Mac / Linux", for_: "nlink をインストール済みのマシン",
    windowsNote: "Windows では PowerShell を使用してください。管理者権限は不要です。", waitingNote: "実行されるのを待っています…",
    connecting: "マシンに接続しています…", installing: "nlink をインストールしています…", checking: "中継サーバー経由の接続を確認しています…",
    hostText: "このマシンには初めて接続します。フィンガープリントを確認してください。",
    hostHint: "マシン側で次のコマンドを実行し、表示が一致することを確認してください。\nssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub",
    hostYes: "確認して続行",
    passwordText: "マシンのパスワード", keyText: "この PC の SSH 鍵のパスフレーズ",
    secretHint: "SSH 接続にのみ使用し、保存しません。", wrong: "認証に失敗しました。もう一度入力してください。", send: "続行",
    added: "{0} を追加しました。ターミナルで次のコマンドを実行すると接続できます。", stopped: "キャンセルしました。", failed: "追加に失敗しました。",
    copy: "コピー", copied: "コピーしました", yes: "接続可能", no: "応答なし", checkingOne: "確認中…",
    newer: "新しいバージョン {0} があります", changes: "変更点", update: "更新", updating: "更新しています…",
    done_update: "この PC の nlink を {0} に更新しました。", "done_update-machines": "登録済みのマシンの更新が終わりました。",
    updateMachines: "登録済みのマシンも更新", updateMachinesNote: "登録済みのマシンの nlink も、同じバージョンに更新してください。接続中の場合は切断されます。",
    guest: "招待されたマシン（有効期限: {0}）", notHere: "この PC からは未設定です。",
    notInAccount: "アカウント未登録", other: "アカウントでの表示名: {0}",
    usage: "今月の使用量: {0} / {1}", usageNoLimit: "今月の使用量: {0}", over: "上限に達しました。中継サーバー経由の接続は約 20 MB で切断されます。",
    bad_user: "ユーザー名の形式が正しくありません。", bad_host: "アドレスまたはポート番号の形式が正しくありません。",
    bad_name: "表示名に使用できるのは a-z、0-9、「.」「_」「-」です。nlink のコマンドと同じ名前は使用できません。",
    bad_busy: "ほかの処理を実行中です。", bad_nossh: "この PC に SSH クライアントがインストールされていません。",
    bad_oldssh: "この PC の SSH クライアントは古いため、この画面からは追加できません。ターミナルで次のコマンドを実行してください。",
    working: "処理しています…", chooseText: "この PC 用の SSH 鍵を作成します。パスフレーズを設定してください。",
    chooseHint: "省略もできますが、その場合、この PC を使える人は誰でもすべてのマシンに接続できます。",
    group: "グループ", groupNote: "家族や職場の人と、マシンを共有できます。最初の人を招待すると、グループができます。",
    membersNote: "メンバーは、それぞれ自分のアカウントで、グループのすべてのマシンにログインできます。",
    admin: "管理者", member: "メンバー", you: "自分", promote: "管理者にする", demote: "管理者から外す", stepDown: "管理者から抜ける", forget: "グループから外す", leave: "グループから抜ける",
    twice: "もう一度押すと実行します",
    oneAdmin: "管理者が 1 人だけです。その人の PC が使えなくなると、グループを変更できなくなります。もう 1 人を管理者にすることをおすすめします。",
    count: "{0} / {1} 人", full: "メンバーは {0} 人までです。新しい人を招待するには、先に誰かをグループから外してください。",
    invite: "メンバーの招待", memberName: "招待する人の名前", groupName: "グループ名（会社名など）", myName: "自分の名前", inviteButton: "招待コードを作成",
    opens: "次のマシンに、すべてのメンバーがログインできるようになります。", opensNote: "見せたくないマシンがある場合は、グループ用に別のアカウントを使用してください。",
    bad_opens: "マシンの一覧が変わりました。内容を確認して、もう一度実行してください。",
    pcAdd: "自分の別の PC", pcAddNote: "別の PC からも、すべてのマシンにログインできるようにします。マシンと同じネットワークにいる必要はありません。", pcButton: "コードを作成",
    code: "招待コードの入力", codeNote: "ほかの人から受け取ったコード、または自分の別の PC で作成したコードを入力してください。", codeButton: "次へ", accept: "参加する",
    notIn: "このアカウントはグループに参加していますが、この PC はまだ追加されていません。追加済みの PC の「自分の別の PC」でコードを作成し、ここに入力してください。",
    invited: "グループ「{0}」に、{1} として招待されています。グループの管理者は、あなたをグループから外すことができます。",
    done_invite: "{0} さんの招待コードを作成しました。{1} までに、{0} さんの PC で次のコマンドを実行してもらってください。",
    done_pc: "コードを作成しました。{1} までに、追加する PC で次のコマンドを実行してください。",
    install: "コードは、コマンドの代わりに nlink config の画面でも入力できます。\nnlink のインストール方法: https://tunnel.navii.online",
    done_promote: "{0} を管理者にしました。", done_demote: "{0} を管理者から外しました。",
    done_forget: "{0} をグループから外し、接続を切断しました。マシンに残されたプログラムや、マシン自体の SSH に登録された鍵は残っています。必要に応じて削除してください。",
    done_leave: "グループ「{0}」から抜けました。", done_join: "グループ「{0}」に参加しました。使用できるマシンは「登録済みのマシン」に表示されます。",
    done_guest: "{0} に {1} までログインできます。ターミナルで次のコマンドを実行すると接続できます。",
    failedWork: "処理に失敗しました。",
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
    add: "Add a machine", byCode: "With a code", bySSH: "Over SSH",
    note_code: "Run one command on the machine to add it. Works with Windows, Mac and Linux. No user name or IP address is needed.",
    note_ssh: "Add a Linux machine or Mac that accepts SSH logins. It must be on the same network as this computer, but only while you add it. You can leave out the user name if it is in your SSH config file.",
    user: "User name on the machine", host: "IP address or host name", name: "Name (optional)", more: "Advanced", port: "SSH port",
    switch: "Allow connections only for a limited time after nlink open is run on the machine (Linux only)",
    newKey: "Set a passphrase",
    newKeyNote: "An SSH key is created for this computer and protected with the passphrase. You can leave it empty, but then anyone who can use this computer can connect to all your machines.",
    pass: "Passphrase", pass2: "Confirm passphrase", passDiffer: "The passphrases do not match.",
    button_code: "Show the command", button_ssh: "Add",
    waiting: "Run this command on the machine within 10 minutes. The code works once.", registering: "Registering…",
    for_windows: "Windows", for_unix: "Mac / Linux", for_: "A machine with nlink installed",
    windowsNote: "On Windows, use PowerShell. No administrator is needed.", waitingNote: "Waiting for it to be run…",
    connecting: "Connecting to the machine…", installing: "Installing nlink…", checking: "Checking the connection through the relay…",
    hostText: "This is the first connection to this machine. Verify its fingerprint.",
    hostHint: "Run this command on the machine and make sure the output matches:\nssh-keygen -lf /etc/ssh/ssh_host_ed25519_key.pub",
    hostYes: "Verified, continue",
    passwordText: "Password for the machine", keyText: "Passphrase of this computer's SSH key",
    secretHint: "Used only for the SSH connection, and not saved.", wrong: "Authentication failed. Please try again.", send: "Continue",
    added: "{0} was added. Run this command in a terminal to connect:", stopped: "Cancelled.", failed: "The machine could not be added.",
    copy: "Copy", copied: "Copied", yes: "Available", no: "No response", checkingOne: "Checking…",
    newer: "Version {0} is available", changes: "What is new", update: "Update", updating: "Updating…",
    done_update: "nlink on this computer was updated to {0}.", "done_update-machines": "The machines were updated.",
    updateMachines: "Update the machines too", updateMachinesNote: "Update nlink on your machines to the same version as well. Their connections are cut.",
    guest: "Shared with you (until {0})", notHere: "Not set up on this computer.",
    notInAccount: "Not in your account", other: "Name in your account: {0}",
    usage: "Used this month: {0} / {1}", usageNoLimit: "Used this month: {0}", over: "The limit is reached. Connections through the relay end after about 20 MB.",
    bad_user: "Invalid user name.", bad_host: "Invalid address or port.",
    bad_name: "A name can contain a-z, 0-9, \".\", \"_\" and \"-\", and cannot be an nlink command.",
    bad_busy: "Something else is in progress.", bad_nossh: "No SSH client is installed on this computer.",
    bad_oldssh: "The SSH client on this computer is too old for this page. Run this command in a terminal:",
    working: "Working…", chooseText: "An SSH key is created for this computer. Choose a passphrase for it.",
    chooseHint: "You can leave it empty, but then anyone who can use this computer can connect to all your machines.",
    group: "Group", groupNote: "Share your machines with your family or your colleagues. The first invitation starts a group.",
    membersNote: "Members log in to all machines of the group, each with an account of their own.",
    admin: "Administrator", member: "Member", you: "you", promote: "Make admin", demote: "Remove as admin", stepDown: "Step down as admin", forget: "Remove from group", leave: "Leave group",
    twice: "Press again to confirm",
    oneAdmin: "There is only one administrator. If they lose their computer, nobody can change the group. Consider making another member an administrator.",
    count: "{0} of {1}", full: "A group can have up to {0} members. To invite someone new, remove another member first.",
    invite: "Invite a member", memberName: "Name of the new member", groupName: "Group name, such as your company", myName: "Your name", inviteButton: "Create invitation code",
    opens: "All members will be able to log in to these machines:", opensNote: "If some of them are not for the others, use another account for the group.",
    bad_opens: "The list of machines has changed. Check it and try again.",
    pcAdd: "Another computer of yours", pcAddNote: "Log in to all machines from another computer too. It does not have to be on their network.", pcButton: "Create code",
    code: "Enter an invitation code", codeNote: "Enter a code that somebody sent you, or one that you created on another computer of yours.", codeButton: "Next", accept: "Join",
    notIn: "Your account is in a group, but this computer has not been added yet. Create a code under \"Another computer of yours\" on one that has, and enter it here.",
    invited: "You are invited into the group {0}, as {1}. Its administrators can remove you from it.",
    done_invite: "The invitation code for {0} was created. Ask them to run these commands on their computer before {1}:",
    done_pc: "The code was created. Run these commands on the other computer before {1}:",
    install: "The code can also be entered on the page of nlink config.\nHow to install nlink: https://tunnel.navii.online/en/",
    done_promote: "{0} is an administrator now.", done_demote: "{0} is not an administrator any more.",
    done_forget: "{0} was removed from the group, and their connections were cut. Programs they left on the machines, and keys they added to the machines' own SSH, are still there. Remove them if necessary.",
    done_leave: "You left the group {0}.", done_join: "You joined the group {0}. Its machines are listed under Machines.",
    done_guest: "You can log in to {0} until {1}. Run this command in a terminal to connect:",
    failedWork: "That did not work.",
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
      ["nlink update", "nlink を最新のバージョンに更新する（この PC と、すべてのマシン）"],
      ["nlink pcs", "アカウントに登録されている PC の一覧を表示する"],
    ],
    answers: [
      ["マシンが「応答なし」になる", "マシンの電源とインターネット接続を確認してください。nlink open で受け付けるように設定したマシンは、マシン側で nlink open を実行するまで接続できません。Mac と Windows に接続できるのは、スリープしておらず、画面にログインしている間です。"],
      ["SSH でマシンを追加できない", "「コードで追加」なら、SSH の設定は不要です。SSH で追加する場合は、同じネットワークに接続し、この PC のターミナルで「ssh ユーザー名@アドレス」を実行してログインできるか確認してください。ログインできない場合は、マシンの SSH サーバーが動作しているか確認してください。Ubuntu では sudo apt install openssh-server でインストールできます。Mac では「システム設定」→「一般」→「共有」の「リモートログイン」をオンにします。"],
      ["「この PC からは未設定です」と表示される", "別の PC で追加したマシンです。この PC からも接続するには、その PC の「自分の別の PC」でコードを作成し、この PC で入力してください。"],
      ["メンバーがグループを抜けたら", "「グループから外す」を実行すると、その人はすべてのマシンに接続できなくなり、接続中の場合は切断されます。電源が入っていないマシンには、次につながったときに反映されます。"],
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
      ["nlink update", "Get the newest nlink, for this computer and all your machines"],
      ["nlink pcs", "List the computers of your account"],
    ],
    answers: [
      ["A machine shows \"No response\"", "Check that it is on and connected to the internet. A machine set to be opened with nlink open accepts no connections until that is run on it. A Mac or a Windows PC can be reached while it is awake and you are logged in at its screen."],
      ["A machine cannot be added over SSH", "\"With a code\" needs no SSH settings. To add it over SSH, join the same network and check that you can log in with \"ssh USER@ADDRESS\" in a terminal on this computer. If not, check that the machine's SSH server is running. On Ubuntu, sudo apt install openssh-server installs it. On a Mac, turn on Remote Login in System Settings > General > Sharing."],
      ["\"Not set up on this computer\" is shown", "The machine was added on another computer. To connect from this one too, create a code under \"Another computer of yours\" there, and enter it here."],
      ["Someone leaves the team", "Use \"Remove from group\". They can no longer connect to any machine, and open connections are cut. A machine that is off follows when it is back."],
      ["The machine's IP address is not known", "Run hostname -I on the machine to see it."],
      ["The IP address of a machine or a computer changed", "There is nothing to set. The address is used only while a machine is added."],
    ],
  },
};
// A choice is kept in a cookie: the page has another port each time, and only cookies are shared between ports.
const chosen = /(?:^|; )nlink-lang=(ja|en)/.exec(document.cookie);
let lang = chosen ? chosen[1] : (navigator.language || "").toLowerCase().startsWith("ja") ? "ja" : "en";
const t = (key, ...fill) => fill.reduce((s, v, i) => s.replaceAll("{" + i + "}", () => v), words[lang][key]);
const $ = (id) => document.getElementById(id);
const show = (id, on) => { $(id).hidden = !on; };
const put = (id, text) => { if ($(id).textContent !== text) $(id).textContent = text; show(id, text !== ""); };

let how = "code"; // to add a machine: with a code, or over ssh
function drawHow() {
  for (const e of document.querySelectorAll("[data-how]")) e.setAttribute("aria-pressed", String(e.dataset.how === how));
  for (const e of document.querySelectorAll("#form .ssh")) e.hidden = how !== "ssh";
  $("form").elements.host.required = how === "ssh";
  $("addNote").textContent = t("note_" + how);
  $("addButton").textContent = t("button_" + how);
}
$("how").onclick = (event) => {
  if (!event.target.dataset.how) return;
  how = event.target.dataset.how;
  put("formError", "");
  drawHow();
};

function speak() {
  document.documentElement.lang = lang;
  for (const e of document.querySelectorAll("[data-t]")) e.textContent = t(e.dataset.t);
  drawHow();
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
    if (!group) show("addPart", true);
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
  drawGroup(got.group, got.machines.some((m) => m.enter));
}

let group = null;

// twice makes a button that acts only when it is pressed again within a few seconds.
function twice(word, act) {
  const button = document.createElement("button");
  button.type = "button";
  button.textContent = t(word);
  let until = 0;
  button.onclick = () => {
    if (Date.now() < until) {
      if (Date.now() > until - 3500) act(); // else it was a double click
      return;
    }
    until = Date.now() + 4000;
    button.textContent = t("twice");
    setTimeout(() => { button.textContent = t(word); }, 4000);
  };
  return button;
}

async function change(what, error) {
  put(error, "");
  try {
    await api("group", what);
    if (what.do === "invite") $("inviteForm").elements.name.value = "";
  } catch (e) {
    put(error, words[lang]["bad_" + e.code] || e.message);
    if (e.code === "opens") account();
  }
  refresh();
}

function memberRow(m, g) {
  const li = document.createElement("li");
  const what = document.createElement("div");
  what.className = "what";
  const name = document.createElement("strong");
  name.textContent = m.name;
  const role = document.createElement("div");
  role.className = "muted";
  role.textContent = t(m.admin ? "admin" : "member") + (m.you ? " (" + t("you") + ")" : "");
  what.append(name, role);
  li.append(what);
  const can = (does, word = does) => li.append(twice(word, () => change({ do: does, name: m.name }, "inviteError")));
  const lastAdmin = m.admin && g.members.filter((o) => o.admin).length === 1;
  if (g.admin && !lastAdmin) can(m.admin ? "demote" : "promote", m.admin && m.you ? "stepDown" : undefined);
  if (g.admin && !m.you) can("forget");
  if (m.you && !lastAdmin) can("leave");
  return li;
}

function drawGroup(g, hasMachines) {
  group = g || null;
  const on = Boolean(g) && !g.notIn;
  show("membersPart", on && (g.several || hasMachines));
  show("pcPart", on && (g.several || hasMachines));
  show("codePart", Boolean(g) && !g.several);
  show("notIn", Boolean(g) && g.notIn);
  show("addPart", !g || g.admin);
  if (!g) return;
  // Whoever comes with a code should not have to look for it.
  if (!g.several && (g.notIn || !hasMachines)) $("addPart").before($("codePart"));
  else $("pcPart").after($("codePart"));
  $("groupTitle").textContent = g.title;
  // Somebody alone has no group to speak of yet, and may not want one.
  $("groupNote").dataset.t = g.title || g.members.length > 1 ? "membersNote" : "groupNote";
  put("groupNote", t($("groupNote").dataset.t));
  $("members").replaceChildren(...g.members.map((m) => memberRow(m, g)));
  show("oneAdmin", g.admin && g.members.length > 1 && g.members.filter((m) => m.admin).length === 1);
  const full = g.most > 0 && g.members.length >= g.most;
  put("count", g.several && g.most > 0 ? t("count", g.members.length, g.most) : "");
  put("full", g.admin && full ? t("full", g.most) : "");
  show("inviteForm", g.admin && !full);
  const f = $("inviteForm").elements;
  // Alone in a group, as after adding another computer, one has not been asked for its name yet.
  $("titleField").hidden = g.members.length > 1;
  $("meField").hidden = g.several;
  f.me.required = !g.several;
  if (g.several && !f.title.value) f.title.value = g.title;
  if (!f.me.value) f.me.value = g.me;
  $("opensList").textContent = g.opens.join(", ");
  show("opens", g.opens.length > 0);
}

$("inviteForm").onsubmit = (event) => {
  event.preventDefault();
  const f = $("inviteForm").elements;
  change({
    do: "invite", name: f.name.value.trim(), title: group.members.length > 1 ? "" : f.title.value.trim(), me: f.me.value.trim() || group.me, opens: group.opens,
  }, "inviteError");
};

$("pcButton").onclick = () => change({ do: "pc" }, "pcError");

$("codeForm").onsubmit = async (event) => {
  event.preventDefault();
  const input = $("codeForm").elements.code;
  put("codeError", "");
  try {
    await api("join", { code: input.value });
    input.value = "";
  } catch (e) { put("codeError", words[lang]["bad_" + e.code] || e.message); }
  refresh();
};

async function accept(yes) {
  try { await api("accept", { yes }); } catch (e) { put("codeError", words[lang]["bad_" + e.code] || e.message); }
  refresh();
}
$("acceptYes").onclick = () => accept(true);
$("acceptNo").onclick = () => accept(false);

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
  let why = "";
  try { await api("logout"); } catch (e) { why = words[lang]["bad_" + e.code] || e.message; }
  await refresh();
  put("logoutError", why);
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
    port: Number(f.port.value) || 22, switch: f.switch.checked, code: how === "code", pass: state.hasKey ? "" : f.pass.value,
  };
  try {
    await api("add", what);
    f.pass.value = f.pass2.value = "";
    show("outcome", false);
  } catch (e) {
    put("formError", words[lang]["bad_" + e.code] || e.message);
    if (e.code === "oldssh") {
      const parts = [what.code ? "nlink add" : "nlink add " + (what.user && what.user + "@") + what.host];
      if (what.name) parts.push("--name " + what.name);
      if (!what.code && what.port !== 22) parts.push("-p " + what.port);
      if (!what.code && what.switch) parts.push("--switch");
      $("formError").append(document.createElement("br"), command(parts.join(" ")));
    }
  }
  refresh();
};

$("question").onsubmit = async (event) => {
  event.preventDefault();
  const q = state.job && state.job.question;
  if (!q) return;
  if (q.kind === "choose" && $("qAnswer").value !== $("qAgain").value) {
    $("qHint").textContent = t("passDiffer");
    $("qHint").className = "error";
    return;
  }
  const answer = q.kind === "host" ? "yes" : $("qAnswer").value;
  $("qAnswer").value = $("qAgain").value = "";
  try { await api("answer", { id: q.id, answer }); } catch { /* it is over; the next refresh shows so */ }
  refresh();
};

$("stop").onclick = async () => {
  try { await api("stop"); } catch { /* as above */ }
  refresh();
};
let asked = 0, outcomeOf = 0, wasDone = true, wasLogged = null;

// Where a job is shown: with what started it.
const place = { update: "updateWork", "update-machines": "updateWork", add: "addWork", pc: "pcWork", join: "codeWork", guest: "codeWork" };

const updateJob = (j) => Boolean(j) && j.do.startsWith("update");

function drawUpdate(s) {
  const own = updateJob(s.job);
  show("updatePart", Boolean(s.newer) || own);
  show("updateRow", Boolean(s.newer) && !(own && !s.job.done));
  if (s.newer) {
    put("newer", t("newer", s.newer.version));
    $("changes").href = "https://updates.navii.online/naviitunnel/#" + s.newer.version;
  }
  show("updateMore", own && s.job.done && Boolean(s.job.machines));
  put("version", "NaviiTunnel " + s.version);
}
for (const [id, path] of [["update", "update"], ["updateMachines", "update-machines"]]) {
  $(id).onclick = async () => {
    let why = "";
    try { await api(path); } catch (e) { why = words[lang]["bad_" + e.code] || e.message; }
    await refresh();
    put("updateError", why);
  };
}

let byCode = false, linesOf = 0;

function drawLines(j) {
  show("lines", true);
  if (linesOf === j.id && !redraw) return; // drawn anew, the button would lose its "copied"
  linesOf = j.id;
  $("lines").replaceChildren();
  const say = (tag, text) => {
    const e = document.createElement(tag);
    if (tag === "p") e.className = "muted";
    e.textContent = text;
    $("lines").append(e);
  };
  for (const l of j.lines) {
    say("h3", t("for_" + l.for));
    $("lines").append(command(l.text));
    if (l.for === "windows") say("p", t("windowsNote"));
  }
  say("p", t("waitingNote"));
}

function drawJob(j) {
  const running = Boolean(j) && !j.done;
  show("job", running);
  show("form", !running);
  show("how", !running);
  show("addNote", !(running && j.do === "add"));
  if (running && j.do === "add" && j.lines) drawLines(j);
  else show("lines", false);
  for (const b of document.querySelectorAll("#membersPart button, #updatePart button, #pcButton, #codePart button")) {
    if (!$("work").contains(b)) b.disabled = running;
  }
  if (!j) return;
  let at = place[j.do] || "membersWork";
  if ($(at).closest("section").hidden) at = "elseWork"; // such as after a leave
  if (!$(at).contains($("work"))) $(at).append($("work"));
  if (j.done) {
    drawOutcome(j);
    return;
  }
  show("outcome", false);
  const q = j.question;
  if (j.step === "waiting") byCode = true;
  else if (j.step === "connecting") byCode = false;
  show("question", Boolean(q));
  show("qYes", Boolean(q));
  if (q && (q.id !== asked || redraw)) {
    if (q.id !== asked) $("qAnswer").value = "";
    asked = q.id;
    const host = q.kind === "host", choose = q.kind === "choose";
    const forKey = /passphrase/i.test(q.text);
    const password = /password/i.test(q.text);
    $("qText").textContent = host ? t("hostText") : choose ? t("chooseText") : forKey ? t("keyText") : password ? t("passwordText") : q.text;
    put("qPrint", host ? q.fingerprint || q.text : "");
    $("qHint").textContent = host ? t("hostHint") : choose ? t("chooseHint") : q.again ? t("wrong") : t("secretHint");
    $("qHint").className = q.again ? "error" : "muted";
    $("qHint").style.whiteSpace = "pre-wrap";
    show("qAnswer", !host);
    show("qAgain", choose);
    if (choose) $("qAgain").value = "";
    $("qAnswer").placeholder = choose ? t("pass") : "";
    $("qAgain").placeholder = t("pass2");
    $("qAgain").setAttribute("aria-label", t("pass2"));
    $("qAnswer").setAttribute("aria-label", $("qText").textContent);
    $("qYes").textContent = host ? t("hostYes") : t("send");
    if (!host) $("qAnswer").focus();
  }
  put("step", q ? "" : t(byCode && j.step === "installing" ? "registering" : j.step));
}

// drawOutcome says once how it ended, above the form. After a failure the form still holds what was typed.
function drawOutcome(j) {
  const again = outcomeOf === j.id;
  if (again && (!redraw || $("outcome").hidden)) return;
  outcomeOf = j.id;
  const failed = Boolean(j.error);
  $("outcomeText").textContent = j.error === "stopped" ? t("stopped")
    : failed ? t(j.do === "add" ? "failed" : "failedWork") : j.do === "add" ? t("added", j.name) : t("done_" + j.do, j.name, j.until);
  $("outcome").className = failed ? "outcome bad" : "outcome";
  $("result").replaceChildren();
  put("jobError", failed && j.error !== "stopped" ? j.error : "");
  for (const line of j.said || []) {
    const p = document.createElement("p");
    p.textContent = line;
    $("result").append(p);
  }
  if (!failed) {
    if (j.do === "add" || j.do === "guest") $("result").append(command("nlink " + j.name));
    if (j.commands) {
      $("result").append(command(j.commands));
      const p = document.createElement("p");
      p.className = "muted";
      p.textContent = t("install");
      $("result").append(p);
    }
    if (j.note) {
      const p = document.createElement("p");
      p.textContent = j.note;
      $("result").append(p);
    }
    if (!again && j.do === "add") $("form").reset();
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
  drawUpdate(s);
  if (!ready) for (const id of ["addPart", "membersPart", "pcPart", "codePart"]) show(id, false);
  show("invited", Boolean(s.invited));
  show("codeForm", !s.invited && !(s.job && !s.job.done && place[s.job.do] === "codeWork"));
  if (s.invited) $("invitedText").textContent = t("invited", s.invited.title, s.invited.name);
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
