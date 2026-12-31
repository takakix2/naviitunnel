package main

// inJapaneseWords has the English as it stands in the source, verbs and all. In the Japanese, %s is the next of them and
// %1 to %9 are by number. What stands for %w and %v is looked up here as well.
var inJapaneseWords = map[string]string{
	shortUsage: `はじめに:
  nlink config                             ブラウザの画面で、下の 2 つを行う
  nlink login                              この PC をアカウントに追加する（ブラウザが開く）
  nlink add --name home                    追加するマシンで実行するコマンドを表示する（home は表示名）。
                                           Windows・Mac・Linux に対応
  nlink add ユーザー名@アドレス --name home
                                           同じネットワークにあり ssh でログインできる Linux マシンや Mac を追加する。
                                           「ssh ユーザー名@アドレス」と同じ書き方で指定する:
                                           nlink add admin@192.168.1.20 --name home

ふだんの使い方:
  nlink home                               home にログインする（どこからでも）
  nlink home コマンド                      home でコマンドを 1 つ実行する
  nlink list                               マシンの一覧
  nlink usage                              今月、中継サーバーを通った通信量

ほかの人を招待する:
  nlink invite home --name alice --for 7d  相手に送るコマンドを表示する
  nlink guests home                        招待した人の一覧
  nlink guests home forget alice           招待を取り消す

グループで使う（すべてのマシンに入れる）:
  nlink members invite bob                 bob を招待する（bob は自分のアカウントでログインする）
  nlink members                            グループのメンバーの一覧
  nlink members forget bob                 bob をグループから外す

やめるとき:
  nlink forget home                        マシンの登録を外す
  nlink logout                             この PC をアカウントから外す

すべてのコマンドは nlink help all で表示します。`,

	usage: `使い方（手元の PC）:
  nlink config                             ブラウザの設定画面を開く（ログイン・マシンの追加・一覧）
  nlink login [中継サーバーの URL]         この PC をアカウントに追加する（Google または Apple）
  nlink logout                             この PC をアカウントから外す
  nlink setup <中継サーバーの URL>         自分の中継サーバーを使う場合: URL を保存する（トークンは標準入力から読む）
  nlink add [--name 名前]                  追加するマシンで実行するコマンドを表示する（Windows・Mac・Linux）
  nlink add [ユーザー名@]アドレス [--name 名前] [-p ポート] [--switch | --always]
                                           同じネットワークにあり ssh でログインできる Linux マシンや Mac を追加する。
                                           指定の仕方は ssh と同じ。
                                           --switch（Linux のみ）を付けると、マシン側で開くまで接続を受け付けない
  nlink 名前 [コマンド...]                 マシンにログインする（どこからでも）
  nlink 名前 --keep [セッション名]         接続が切れても続くシェルにログインし、切れたら自動で戻る
                                           （マシンに berthd が必要）
  nlink list                               マシンの一覧
  nlink pcs                                アカウントに登録されている PC の一覧
  nlink pcs forget 名前                    PC をアカウントから外し、接続を切断する
  nlink pcs invite                         別の PC を追加する（どのネットワークからでも）
  nlink members                            グループのメンバーの一覧。メンバーはすべてのマシンにログインできる
  nlink members invite 名前 [--group グループ名] [--as 自分の名前] [--yes]
                                           招待する相手が実行するコマンドを表示する（相手は自分のアカウントを使う）
  nlink members promote 名前               管理者にする（マシンの追加、招待、取り消しができる）。demote 名前 で戻す
  nlink members forget 名前                グループから外し、接続を切断する
  nlink members leave                      自分がグループから抜ける
  nlink update                             nlink を最新のバージョンに更新する（この PC と、すべてのマシン）
  nlink update 名前...                     指定したマシンの nlink を、この PC と同じバージョンに更新する（どこからでも）。
                                           接続中の場合は切断される。更新後に接続できないマシンは、元のバージョンに戻る。
                                           Windows のマシンは、公開中の最新のバージョンに更新される
  nlink usage                              今月、中継サーバーを通った通信量と上限
  nlink account delete                     アカウントと、中継サーバーにある情報を削除する
  nlink forget 名前                        マシンの登録を外し、接続を切断する
  nlink invite マシン [--name 相手] [--for 1h] [--command コマンド] [--welcome コマンド]
                                           別のネットワークにいる人を招待するコマンドを表示する（1 回だけ有効）。
                                           --welcome のコマンドの結果は、参加したときに相手に表示される
  nlink guests マシン [forget 相手]        招待した人の一覧。forget で取り消し、接続を切断する
  nlink join コード [--name 名前]          招待を受ける。アカウントはグループへの招待でのみ必要。コードを - にすると標準入力から読む
  nlink version | licenses

マシン側:
  nlink open [--for 8h]                    --switch で追加したマシン: 一定の時間、接続を受け付ける
  nlink close                              --switch で追加したマシン: 受け付けを止め、接続中の人も切断する
  nlink status [--json]                    受け付けているかどうかと、ログインの記録
マシン側（add を使わない場合）:
  nlink setup --machine <中継サーバーの URL>  マシンの鍵を作り、ID を表示する
  nlink serve [--to ホスト:ポート]         このマシンの sshd への接続を受け付ける
  nlink service install [--own-sshd --key 公開鍵]  再起動しても受け付ける（systemd の Linux、Mac、Windows）
  nlink service status | uninstall
手元の PC（add を使わない場合）:
  nlink enroll 名前 ID                     そのマシンを、付けた名前で中継サーバーに登録する
  nlink connect 名前                       ssh の設定用:  ProxyCommand nlink connect 名前
ログインしている場合、enroll に ID は不要。マシンで次を実行した結果を入力する:
  nlink prove グループ 時刻`,

	// a group
	"this computer is not in your group yet. On one that is, run  nlink pcs invite , and here what it prints": "この PC はまだグループに入っていません。グループに入っている PC で nlink pcs invite を実行し、表示されたコマンドをこの PC で実行してください",
	"only an administrator may do that":                                                                "この操作は管理者のみ行えます",
	"somebody else changed the group at the same time; try again":                                      "ほかの人が同時にグループを変更しました。もう一度実行してください",
	"%s does not know of this yet: %v":                                                                 "%s にはまだ伝わっていません: %s",
	"A machine that is off or closed learns of it when it is back.":                                    "電源が切れているマシンや受け付けていないマシンには、次につながったときに伝わります。",
	"its nlink is older than this one: run  nlink update":                                              "マシンの nlink が古いバージョンです。nlink update で更新してください",
	"it could not be reached: %w":                                                                      "接続できませんでした: %s",
	"this machine is in another group: add it again on its network":                                    "このマシンは別のグループに入っています。同じネットワークで追加し直してください",
	"no member is called %s: see  nlink members":                                                       "%s というメンバーはいません。nlink members で確認してください",
	"On the other computer, install nlink and run these before %s:":                                    "追加する PC に nlink をインストールし、%s までに次を実行してください。",
	"Send this to %s, who installs nlink and runs it before %s:":                                       "次のコマンドを %s に送ってください。nlink をインストールし、%s までに実行してもらいます。",
	"nothing was changed":                                                                              "変更しませんでした",
	"this computer is in that group already":                                                           "この PC はすでにこのグループに入っています",
	"you are in a group already: leave it first, with  nlink members leave":                            "すでに別のグループに入っています。先に nlink members leave で抜けてください",
	"you are in a group already: leave it first":                                                       "すでに別のグループに入っています。先に抜けてください",
	"you have machines of your own: use another account":                                               "このアカウントには自分のマシンがあります。グループには別のアカウントで参加してください",
	"the permit is over, or was used":                                                                  "この招待は期限が切れているか、すでに使われています",
	"there are others in the group":                                                                    "グループにほかのメンバーがいます",
	"leave the group first":                                                                            "先にグループから抜けてください",
	"this is for another computer of whoever made it. For another person:  nlink members invite NAME":  "これは、作成した人の別の PC を追加するためのコードです。ほかの人を招待するには nlink members invite を使います",
	"You are invited into the group %s, as %s. Its administrators can take you out again. Join? [y/N]": "グループ「%s」に %s として招待されています。管理者はあなたをグループから外すことができます。参加しますか？ [y/N]",
	"You are in the group %s. Its machines:":                                                           "グループ「%s」に参加しました。使えるマシン:",
	"you are in no group: it begins with  nlink members invite NAME":                                   "グループに入っていません。nlink members invite で最初の人を招待すると始まります",
	"you are in no group":                                                                              "グループに入っていません",
	"that is you: use  nlink members leave":                                                            "それは自分自身です。nlink members leave を使ってください",
	"%s is an administrator now":                                                                       "%s を管理者にしました",
	"%s is no administrator any more":                                                                  "%s を管理者から外しました",
	"%s is out of the group, and their connections are cut.\nWhat they left on the machines themselves is still there: programs, and keys for the machine's own ssh.": "%s をグループから外し、接続を切断しました。\nマシンに残したプログラムや、マシン自体の ssh に登録した鍵は残っています。必要に応じて削除してください。",
	"You are in no group. To let others in to all your machines:  nlink members invite NAME":                                                                          "グループに入っていません。ほかの人がすべてのマシンに入れるようにするには nlink members invite を使います",
	"%s administrator":        "%s 管理者",
	"%s member":               "%s メンバー",
	"%s administrator  (you)": "%s 管理者  （自分）",
	"%s member  (you)":        "%s メンバー  （自分）",
	"There is one administrator. If they lose their computer, nobody can change the group:  nlink members promote NAME": "管理者が 1 人だけです。その人の PC が使えなくなると、グループを変更できなくなります。nlink members promote でもう 1 人を管理者にしてください",
	"what your group is called, such as your company":                                                                   "グループの名前（会社名など）",
	"what the others will call you, if the group is new":                                                                "グループを始めるときの自分の名前",
	"do not ask": "確認せずに進める",
	"for a group, and to be logged in to: do not ask":                      "グループへの招待: 確認せずに参加する",
	"the group's name can have up to 60 letters, and none of  < > & \" \\": "グループ名は 60 文字までです。< > & \" \\ は使えません",
	"the group is full: it can have up to %d members":                      "グループの人数が上限に達しています。メンバーは %s 人までです",
	"the group is full": "グループの人数が上限に達しています。グループの管理者に連絡してください",
	"a member is called %s already: choose another name":                                      "%s というメンバーがすでにいます。別の名前にしてください",
	"All members of the group can log in to all of these:\n\n%s":                              "グループのメンバーは、次のすべてのマシンにログインできるようになります。\n\n%s",
	"If some of them are not for the others, use another account for the group. Go on? [y/N]": "見せたくないマシンがある場合は、グループ用に別のアカウントを使ってください。続けますか？ [y/N]",
	"you are the only one in the group":                                                       "グループにはほかに誰もいません",
	"the last administrator has to stay":                                                      "最後の管理者は抜けられません。先にほかのメンバーを管理者にしてください",
	"You are out of the group %s":                                                             "グループ「%s」から抜けました",
	"this is an invitation into a group: run  nlink login  first, and then this again":        "これはグループへの招待です。先に nlink login を実行し、その後でもう一度実行してください",
	"%s  added %s  (not in the group: nlink pcs invite)":                                      "%s  追加 %s  （グループ未参加: nlink pcs invite で追加できます）",

	// update
	"could not see whether there is a newer version: %v":    "新しいバージョンを確認できませんでした: %s",
	"this computer is up to date (%s)":                      "この PC は最新です（%s）",
	"updating this computer to %s...":                       "この PC を %s に更新しています…",
	"this computer was updated to %s":                       "この PC を %s に更新しました",
	"the server answered %d":                                "サーバーの応答: %s",
	"could not download it: %w":                             "ダウンロードできませんでした: %s",
	"it is larger than it can be":                           "サイズが大きすぎます",
	"the download is not signed by us; nothing was changed": "ダウンロードしたファイルの署名が正しくありません。何も変更していません",
	"the download has no %s":                                "ダウンロードしたファイルに %s がありません",
	"the new program does not run here":                     "新しいバージョンは、この PC で動作しません",
	"this nlink is not the one in ~/.nlink/bin, so it is left as it is. This installs the new one:\n\n  %s": "この nlink は ~/.nlink/bin のものではないため、更新しません。次のコマンドで新しいバージョンをインストールできます:\n\n  %s",
	"this login came through nlink itself. Update this machine from your own computer: nlink update NAME":   "このログインは nlink を経由しています。自分の PC から更新してください: nlink update 名前",
	"%s was updated":                "%s を更新しました",
	"%s is up to date":              "%s は最新です",
	"%s was not updated: %v":        "%s を更新できませんでした: %s",
	"not all machines were updated": "更新できなかったマシンがあります",
	"it did not answer":             "応答がありませんでした",
	"the new nlink could not be reached there, so the machine goes back to the one it had": "更新後の nlink に接続できませんでした。マシンは元のバージョンに戻ります",
	"nlink does not run as a service there, so it can only be updated by hand":             "このマシンの nlink はサービスとして動作していないため、手動で更新する必要があります",
	"it may be being updated right now: %w":                                                "ほかの人が更新中の可能性があります: %s",
	"its nlink was too old for a group, and could not be updated: %w":                      "nlink がグループに対応していない古いバージョンで、更新もできませんでした: %s",

	// login, logout, the account
	"Log in with Google or Apple in the browser of this computer:\n\n  %s":    "この PC のブラウザで、Google または Apple のアカウントにログインしてください。\n\n  %s",
	"(could not open a browser: %v)":                                          "（ブラウザを開けませんでした: %s）",
	"Logged in.":                                                              "ログインしました。",
	"Logged out.":                                                             "ログアウトしました。",
	"no login arrived; try again":                                             "ログインが完了しませんでした。もう一度お試しください",
	"this computer is logged in already; nlink logout  first":                 "この PC はログイン済みです。別のアカウントを使うには、先に nlink logout を実行してください",
	"this computer is not logged in":                                          "この PC はログインしていません",
	"this is for a login: run  nlink login":                                   "ログインが必要です。nlink login を実行してください",
	"this computer uses the relay %s; to log in to %s, move %s away first":    "この PC は中継サーバー %s を使用しています。%s にログインするには、先に %s を別の場所に移動してください",
	"this relay has no logins: use  nlink setup <relay-url>  and its token":   "この中継サーバーはログインに対応していません。nlink setup <中継サーバーの URL> とトークンで設定してください",
	"the relay refused the login: %w":                                         "ログインできませんでした: %s",
	"this address is not invited yet":                                         "このアカウントでは、まだ利用できません",
	"too many new accounts today; try again tomorrow":                         "本日の新規登録は受付を終了しました。明日以降にもう一度お試しください",
	"too many new accounts for this address this month; try again next month": "このアカウントでの今月の新規登録は、上限に達しました。来月以降にもう一度お試しください",
	"the address is not verified":                                             "メールアドレスが確認されていないアカウントです",
	"log in with Google or Apple":                                             "Google または Apple のアカウントでログインしてください",
	"the login is old: log in again":                                          "ログインの有効期限が切れました。もう一度ログインしてください",
	"that is a different account":                                             "別のアカウントです",
	"the account could not be deleted; try again":                             "アカウントを削除できませんでした。もう一度お試しください",
	"you are not logged in: run  nlink login  (with a relay of your own:  nlink setup <relay-url>)":                                    "ログインしていません。nlink login を実行してください（自分の中継サーバーを使う場合は nlink setup <中継サーバーの URL>）",
	"This deletes your account: no computer of yours can log in to your machines through the relay after it.\nType  delete  to go on:": "アカウントを削除します。削除すると、どの PC からも、中継サーバー経由でマシンにログインできなくなります。\n続けるには delete と入力してください:",
	"nothing was deleted":                      "削除を中止しました",
	"Your account is deleted.":                 "アカウントを削除しました。",
	"%-20s %s  added %s%v":                     "%s %s  追加 %s%s",
	"this one":                                 "この PC",
	"no computer is called %s: see  nlink pcs": "%s という PC はありません。nlink pcs で確認してください",
	"more than one computer is called %s: give the id that  nlink pcs  shows":              "%s という PC が複数あります。nlink pcs で表示される ID を指定してください",
	"that is this computer: use  nlink logout":                                             "この PC です。nlink logout を使用してください",
	"%s is out of your account, and its connections are cut":                               "%s をアカウントから外し、接続を切断しました",
	"%s through the relay this month":                                                      "今月、中継サーバーを通った通信量: %s",
	"%s of %s through the relay this month; it starts anew at %s":                          "今月、中継サーバーを通った通信量: %s / %s（%s にリセットされます）",
	"That is all of it: until then, a connection through the relay ends after about 20 MB": "上限に達しました。リセットされるまで、中継サーバー経由の接続は約 20 MB で切断されます",
	"What connects directly does not count":                                                "直接接続の通信は含まれません",

	// the page
	"The page is open in the browser of this computer:\n\n  %s\n\nIt ends when you close the page, or with Ctrl-C.": "この PC のブラウザで設定画面を開きました。\n\n  %s\n\n画面を閉じるか、Ctrl-C を押すと終了します。",
	"this computer has no screen to open a browser on; use  nlink login  and  nlink add":                            "この PC にはブラウザを開ける画面がありません。nlink login と nlink add を使用してください",
	"stopped on the page": "画面で中止しました",

	// adding machines
	"usage: nlink add [[USER@]ADDRESS] [--name NAME] [-p PORT] [--switch | --always]\nUSER and ADDRESS are the machine's, as in  ssh USER@ADDRESS. Without them it prints a line to run on the machine": "使い方: nlink add [[ユーザー名@]アドレス] [--name 名前] [-p ポート] [--switch | --always]\nユーザー名とアドレスは、追加するマシンのものです（ssh ユーザー名@アドレス と同じ）。省略すると、追加するマシンで実行するコマンドを表示します",
	"Run this on the machine; it needs nlink first:\n\n  %s":           "追加するマシンで、次のコマンドを実行してください（nlink が必要です）。\n\n  %s",
	"Run this on the machine to add, within 10 minutes.":               "追加するマシンで、次のコマンドを 10 分以内に実行してください。",
	"Linux or Mac:\n\n  %s":                                            "Linux / Mac:\n\n  %s",
	"Waiting for it...":                                                "実行されるのを待っています...",
	"%s is %s on %s":                                                   "%1: %3 のユーザー %2",
	"nobody ran it on the machine in time. Start again for a new line": "時間内に実行されませんでした。もう一度実行して、新しいコマンドを表示してください",
	"--switch needs the machine's address":                             "--switch を使うには、マシンのアドレスを指定してください",
	"the user name %q has a space in it, and nlink cannot log in with that. Use another user of this computer": "ユーザー名 %s に空白が含まれているため、nlink ではログインできません。この PC の別のユーザーで実行してください",
	"nlink cannot log in with the user name %q. Use another user of this computer":                             "nlink では、ユーザー名 %s でログインできません。この PC の別のユーザーで実行してください",
	"that code is for another relay":                                                                 "別の中継サーバー用のコードです",
	"that code has been used already. Ask for a new one":                                             "このコードは使用済みです。新しいコードを受け取ってください",
	"there is no terminal to ask at whether this computer may be logged in to; if it may, add --yes": "確認を表示できるターミナルがありません。ログインを許可する場合は --yes を付けてください",
	"The computer %q asks to log in to this one (%s) from anywhere, as %s.\nIt could do all that %s can do here. Only agree if you or someone you trust made this code. Agree? [y/N]": "PC %s が、このマシン（%s）にユーザー %s としてログインできるようになります。\nユーザー %s が行えるすべての操作が可能になります。自分または信頼できる人が発行したコードの場合だけ、許可してください。許可しますか? [y/N]",
	"Done. %q can log in to this computer from anywhere now.\nTo end that:  %s service uninstall":                                                                                     "追加しました。PC %s から、どこからでもこのマシンにログインできます。\n解除するコマンド:  %s service uninstall",
	"the computer that made the code did not answer. Start again there":                                                                                                               "コードを発行した PC から応答がありません。その PC でもう一度やり直してください",
	"That PC can be reached while it is awake and you are signed in to Windows.":                                                                                                      "この PC には、スリープ中でなく、Windows にサインインしている間に接続できます。",
	"Getting OpenSSH from Microsoft...":                                                                     "Microsoft から OpenSSH をダウンロードしています...",
	"cannot get OpenSSH from Microsoft: %w":                                                                 "Microsoft から OpenSSH をダウンロードできませんでした: %s",
	"it was not started again yet":                                                                          "まだ再起動していません",
	"the last update is not settled yet; try again in a minute":                                             "前の更新の確認が終わっていません。1 分ほど待ってから、もう一度実行してください",
	"could not see whether there is a newer version: %w":                                                    "新しいバージョンを確認できませんでした: %s",
	"--switch and --always are opposites":                                                                   "--switch と --always は同時に指定できません",
	"Checking the connection...":                                                                            "接続を確認しています...",
	"Added %s. Connect from anywhere with:\n\n  nlink %s":                                                   "%s を追加しました。どこからでも、次のコマンドで接続できます。\n\n  nlink %s",
	"could not add %s: %w":                                                                                  "%s を追加できませんでした: %s",
	"installed, but the connection check failed: %w":                                                        "インストールしましたが、接続を確認できませんでした: %s",
	"installed, but logging in failed: %w":                                                                  "インストールしましたが、ログインできませんでした: %s",
	"it has no sh. A machine with Windows is added with  nlink add --name NAME":                             "マシンに sh がありません。Windows のマシンは nlink add --name 名前 で追加してください",
	"could not log in there":                                                                                "ログインできませんでした",
	"there is no nlink there that could be updated":                                                         "更新できる nlink がマシンにありません",
	"sending the program: %w":                                                                               "プログラムを送信できませんでした: %s",
	"it stopped answering":                                                                                  "マシンからの応答がなくなりました",
	"unexpected reply: %q":                                                                                  "予期しない応答です: %s",
	"unexpected reply: no usable host key or user":                                                          "予期しない応答です: ホスト鍵またはユーザー名がありません",
	"unexpected reply: the machine signed no proof":                                                         "予期しない応答です: マシンの署名がありません",
	"it runs %q; only Linux machines and Macs can be added over ssh":                                        "このマシンの OS は %s です。SSH で追加できるのは Linux マシンと Mac です",
	"%w; choose one with --name":                                                                            "%s。--name で名前を指定してください",
	"%s is already another machine; choose another with --name":                                             "%s は別のマシンの名前です。--name で別の名前を指定してください",
	"%s is already another machine; pick another name, or  nlink forget %s  first":                          "%s は別のマシンの名前です。別の名前にするか、先に nlink forget %s を実行してください",
	"there is no nlink for %s; build one and pass it with --bin":                                            "%s 用の nlink がありません。ビルドして --bin で指定してください",
	"%s is missing: ./build.sh makes it, or pass one with --bin":                                            "%s がありません。./build.sh で作成するか、--bin で指定してください",
	"To let you in, someone there has to open it:\n\n  ~/.nlink/bin/nlink open\n\n%v":                       "接続するには、マシン側で次を実行して受け付けを開始してください。\n\n  ~/.nlink/bin/nlink open\n\n%s",
	"To let you in, someone there has to open it:\n\n  ~/.nlink/bin/nlink open":                             "接続するには、マシン側で次を実行して受け付けを開始してください。\n\n  ~/.nlink/bin/nlink open",
	"To keep it running after a reboot, run this once on that machine:\n\n  sudo loginctl enable-linger %s": "再起動後も動作させるには、マシン側で次を 1 回実行してください。\n\n  sudo loginctl enable-linger %s",
	"%q cannot be a name: use a-z, 0-9, '.', '_', '-'":                                                      "%s は名前に使用できません。a-z、0-9、「.」「_」「-」を使用してください",
	"%q cannot be a name: it is a command":                                                                  "%s はコマンドの名前なので、使用できません",
	"the other side stopped before the service was started":                                                 "サービスを開始する前に、相手側が終了しました",
	"this login came through the relay; a computer can only be added from the machine's own network":        "中継サーバー経由でログインしています。追加は、マシンと同じネットワークから行ってください",
	"that machine cannot reach the relay: %w":                                                               "マシンから中継サーバーに接続できません: %s",
	"unknown mode %q":                       "不明なモードです: %s",
	"--switch is for Linux machines so far": "--switch は、現在 Linux マシンだけに対応しています",
	"nobody is logged in at the screen of this Mac as this user; log in there first": "この Mac の画面に、このユーザーでログインしていません。先にログインしてください",
	"That Mac can be reached while it is awake and you are logged in at its screen.": "この Mac に接続できるのは、スリープしておらず、画面にログインしている間です。",
	"sshd is not installed on this machine":                                          "このマシンに sshd がインストールされていません",
	"ports 2222 to 2260 are all taken on this machine":                               "このマシンでは、2222 から 2260 までのポートがすべて使用中です",

	// machines, and entering them
	"%s  (you are a guest, until %s)":                           "%s  （招待されています。%s まで）",
	"%s  (not in your account)":                                 "%s  （アカウントに登録されていません）",
	"%s  (not from this computer: add it on its network first)": "%s  （この PC からは未設定です。マシンと同じネットワークで追加してください）",
	"%s  (in your account: %s)":                                 "%s  （アカウントでの名前: %s）",
	"%s was enrolled by hand; add it from its own network first:  nlink add [USER@]ADDRESS --name %s": "%s は手動で登録されています。先に、同じネットワークから追加してください:  nlink add [ユーザー名@]アドレス --name %s",
	"no machine is called %s. See  nlink list  and  nlink help":                                       "%s というマシンはありません。nlink list と nlink help を確認してください",
	"no machine is called %s: see  nlink list":                                                        "%s というマシンはありません。nlink list で確認してください",
	"no machine is called %s":                                                                         "%s というマシンはありません",
	"can't reach %s: it is off, offline, or closed":                                                   "%s に接続できません。電源が切れているか、オフラインか、接続を受け付けていません",
	"%s is no longer enrolled at the relay":                                                           "%s は中継サーバーに登録されていません",
	"%s did not answer in 15s":                                                                        "%s から 15 秒以内に応答がありませんでした",
	"cannot reach the relay: %w":                                                                      "中継サーバーに接続できません: %s",
	"relay: %w (%s)":                                                                                  "中継サーバーの応答: %s (%s)",
	"relay: %w":                                                                                       "中継サーバーの応答: %s",
	"unexpected reply":                                                                                "予期しない応答です",
	"unauthorized":                                                                                    "認証できませんでした",
	"not your machine":                                                                                "このアカウントのマシンではありません",
	"the machine's proof is wrong or old":                                                             "マシンの署名が正しくないか、期限が切れています",
	"there is a letter already":                                                                       "同じ招待がすでにあります",
	"this month's data through the relay is used up, so this connection ended after about 20 MB.\nCommands still work, and so does everything that connects directly (as on the same network). It starts anew next month": "今月の中継サーバー経由の通信量が上限に達したため、約 20 MB で切断しました。\nコマンドの実行と、直接接続（同じネットワークなど）は引き続き利用できます。通信量は来月リセットされます",
	"the relay does not accept this computer (is its clock right?); log in again": "中継サーバーがこの PC を受け付けませんでした。PC の時刻を確認し、もう一度ログインしてください",
	"that machine is no longer yours":                                             "このマシンは、もうアカウントに登録されていません",
	"%s can no longer be reached":                                                 "%s の登録を外しました",
	"%s may wait at the relay now":                                                "%s を中継サーバーに登録しました",
	"cannot serve":                                                                "接続を受け付けられません",

	// --keep
	"--keep takes one name at most:  nlink NAME --keep [SESSION]":                            "--keep に指定できる名前は 1 つだけです:  nlink 名前 --keep [セッション名]",
	"--keep is not for invited computers: what runs there would outlast the invitation":      "招待された PC では --keep を使用できません（招待の期限後もシェルが残るため）",
	"--keep needs a terminal; without one, use  berth send  and  berth peek  on the machine": "--keep にはターミナルが必要です。ターミナルがない場合は、マシン側で berth send と berth peek を使用してください",
	"%s has no berthd, so this shell will end with the connection":                           "%s に berthd がないため、接続が切れるとシェルも終了します",
	"stopped. What runs in %s goes on; to go back:  nlink %s --keep %s":                      "終了しました。%s で実行中のものは続いています。戻るには:  nlink %s --keep %s",
	"%s is not there any more: it ended, or %s was restarted":                                "%s はもうありません。終了したか、%s が再起動されました",
	"%s on %s ended with %d":                           "%s（%s）は終了コード %s で終了しました",
	"not trying again":                                 "再接続を中止しました",
	"%scut off from %s; going back in. Ctrl-C to stop": "%s%s との接続が切れました。再接続しています（Ctrl-C で中止）",
	"not yet: %v":                                      "まだ接続できません: %s",
	"no reason given":                                  "理由は不明です",

	// invitations
	"usage: nlink invite MACHINE [--name GUEST] [--for 1h] [--command COMMAND] [--welcome COMMAND]":                           "使い方: nlink invite マシン [--name 相手] [--for 1h] [--command コマンド] [--welcome コマンド]",
	"usage: nlink guests MACHINE [forget GUEST]":                                                                              "使い方: nlink guests マシン [forget 相手]",
	"usage: nlink join CODE [--name NAME] [--relay URL]   (- reads it from stdin; or set NLINK_INVITE)":                       "使い方: nlink join コード [--name 名前] [--relay URL]   （- で標準入力から読む。環境変数 NLINK_INVITE でも指定可）",
	"%s can log in to %s as %s until %s, and do there what %v can.\nWhoever has this first gets in. It works once, until %s:": "%s は、%2 に %3 として %4 までログインできます。できることの範囲: %5\n次のコマンドを相手に送ってください。最初に使用した人だけがログインでき、有効なのは 1 回だけ、%6 までです。",
	"that one command": "指定したコマンドだけ",
	"They run that on Linux, a Mac or in Git Bash; it brings nlink along.":        "相手は、これを Linux・Mac・Git Bash で実行します（nlink も同時に入ります）。",
	"In PowerShell on Windows, this instead:\n\n%s":                               "Windows の PowerShell では、代わりに次を実行します。\n\n%s",
	"With nlink there already:  %s":                                               "nlink が入っている場合:  %s",
	"They run that; they need nlink first.":                                       "相手は、nlink を入れてからこれを実行します。",
	"To take it back:  nlink guests %s forget %s":                                 "取り消すには:  nlink guests %s forget %s",
	"%q is not a length of time, such as 1h or 7d":                                "%s は期間として読めません。1h や 7d のように指定してください",
	"an invitation can last for 1m to 90d":                                        "招待の期間は、1m（1 分）から 90d（90 日）までです",
	"%s is not a machine you added from this computer: see  nlink list":           "%s は、この PC から追加したマシンではありません。nlink list で確認してください",
	"%s: %w (closed, or its nlink is older than this one:  nlink add  renews it)": "%s: %s（接続を受け付けていないか、マシンの nlink が古い可能性があります。nlink add で更新できます）",
	"%-20s until %s": "%s %s まで",
	"%s can no longer reach %s, and their connections are cut":                                                          "%s の %s への招待を取り消し、接続を切断しました",
	"%s was not at the relay; their key is off %s":                                                                      "%s は中継サーバーに登録されていませんでした。%s から鍵を削除しました",
	"their key is still on the machine, though the relay lets them no further: %w":                                      "中継サーバーでは取り消しましたが、マシンに鍵が残っています: %s",
	"that is not a whole invitation: it has 20 letters and digits, as in  ABCDE-12345-FGHJK-67890":                      "招待コードが正しくありません。ABCDE-12345-FGHJK-67890 のような、20 文字の英数字です",
	"there is no such invitation: it is mistyped, or its hour is over. Ask for a new one":                               "招待が見つかりません。入力が間違っているか、有効期限が切れています。新しい招待を依頼してください",
	"what the relay has under that code was not made with it":                                                           "招待の内容を確認できませんでした",
	"that invitation is damaged":                                                                                        "招待の内容が壊れています",
	"your invitation is over, or was taken back. Ask for a new one":                                                     "招待の期限が切れたか、取り消されました。新しい招待を依頼してください",
	"this invitation has been used already. Ask for a new one; and if it was not you who used it, tell whoever sent it": "この招待は使用済みです。新しい招待を依頼してください。自分で使用していない場合は、送った人に知らせてください",
	"this invitation was used already, or was taken back":                                                               "この招待は使用済みか、取り消されています",
	"this invitation is too old":                                                                                        "この招待は期限が切れています",
	"the invitation was not accepted: %w":                                                                               "招待を受けられませんでした: %s",
	"you have a machine called %s already: choose another with --name":                                                  "%s という名前のマシンがすでにあります。--name で別の名前を指定してください",
	"You can log in until %s:\n\n  %s %s [COMMAND...]":                                                                  "%s までログインできます。\n\n  %s %s [コマンド...]",
	"From %s (the commands it names run there):\n\n%s":                                                                  "%s からのメッセージ（書かれているコマンドは、そのマシンで実行します）:\n\n%s",
	"logging in: %w":                   "ログインできませんでした: %s",
	"the invitation to %s ended at %s": "%s への招待は、%s に終了しました",
	"there is no ssh program here: give a command, such as  nlink %s uptime": "この PC に ssh がありません。nlink %s uptime のように、コマンドを指定してください",
	"there is no ssh program here to take the option %s":                     "この PC に ssh がないため、オプション %s は使用できません",
	"authorized_keys is busy: %w":                                            "authorized_keys が使用中です: %s",
	"that is not one plain ssh public key":                                   "SSH の公開鍵として読めません",
	"bad name":                                                               "名前が正しくありません",
	"bad request":                                                            "要求の内容が正しくありません",
	"the command must be one line":                                           "コマンドは 1 行で指定してください",
	"it gave no answer that this program knows":                              "予期しない応答です",

	// the key of this computer
	"Creating an SSH key for this computer.\nChoose a passphrase to protect it. You'll enter it once each time you sign in to this computer.\nLeave it empty for none, but then anyone who gets this computer can reach all your machines.": "この PC の SSH 鍵を作成します。\n鍵を保護するパスフレーズを決めてください。PC にサインインするたびに、1 回入力します。\n空のままでも作成できますが、この PC を手に入れた人は、すべてのマシンに接続できます。",
	"Passphrase:":                                  "パスフレーズ:",
	"Confirm passphrase:":                          "パスフレーズ（確認）:",
	"Passphrases don't match. Try again.":          "パスフレーズが一致しません。もう一度入力してください。",
	"Wrong passphrase. Try again.":                 "パスフレーズが違います。もう一度入力してください。",
	"a passphrase can only be typed at a terminal": "パスフレーズは、ターミナルでのみ入力できます",
	"%s is not an Ed25519 key":                     "%s は Ed25519 の鍵ではありません",
	"%s is damaged: %v":                            "%s が壊れています: %s",
	"%s is damaged":                                "%s が壊れています",
	"this machine has no key yet: run  nlink setup --machine <relay-url>": "このマシンの鍵がまだありません。nlink setup --machine <中継サーバーの URL> を実行してください",

	// a relay of one's own, and machines without add
	"%q is not a URL": "%s は URL ではありません",
	"the relay URL must start with https:// (the token is sent to it)": "中継サーバーの URL は https:// で始まる必要があります（トークンを送信するため）",
	"no relay is set up yet: run  nlink setup <relay-url>":             "中継サーバーが設定されていません。nlink setup <中継サーバーの URL> を実行してください",
	"token:": "トークン:",
	"the token must be at least 32 characters": "トークンは 32 文字以上にしてください",
	"saved to %s": "%s に保存しました",
	"this machine already uses the relay %s; to change that, remove %s there first":              "このマシンは、すでに中継サーバー %s を使用しています。変更するには、先にマシン側の %s を削除してください",
	"On the machine, within 5 minutes, run:\n\n  nlink prove %s %d\n\nand paste what it prints:": "5 分以内に、マシン側で次を実行してください。\n\n  nlink prove %s %s\n\n表示された内容を貼り付けてください:",
	"that is not what  nlink prove  prints":                                                      "nlink prove の結果として読めません",
	"that is not a machine id:  nlink setup --machine  prints it":                                "マシンの ID ではありません。nlink setup --machine で表示されます",
	"after a login:  nlink enroll NAME":                                                          "ログインしている場合は、名前だけを指定してください:  nlink enroll 名前",
	"usage: nlink prove GROUP TIME":                                                              "使い方: nlink prove グループ 時刻",
	"this login came through the relay; run this from the machine's own network":                 "中継サーバー経由でログインしています。マシンと同じネットワークから実行してください",
	"that is not a group":                                                            "グループとして読めません",
	"that is not a machine's proof":                                                  "マシンの署名として読めません",
	"the relay refused the token; run  nlink setup  again":                           "中継サーバーがトークンを受け付けませんでした。もう一度 nlink setup を実行してください",
	"another machine is serving with this machine's key (a copied disk?)":            "別のマシンが、このマシンの鍵で動作しています（ディスクを複製した可能性があります）",
	"the relay does not know this machine: run  nlink enroll NAME ID  where you are": "このマシンは中継サーバーに登録されていません。手元の PC で nlink enroll 名前 ID を実行してください",
	"no sshd at %s: %w":                                                              "%s に sshd がありません: %s",
	"the sshd at %s did not answer: %w":                                              "%s の sshd が応答しません: %s",
	"the sshd at %s lets a client in with no credentials at all":                     "%s の sshd は、認証なしでログインできる設定です",
	"the sshd at %s accepts logins by %s.\nServing it would open that login to anyone who gets past the relay.\nTurn it off (PasswordAuthentication no, KbdInteractiveAuthentication no), point --to at a key-only sshd,\nor pass --allow-password if you mean it": "%s の sshd は、%s でのログインを受け付けています。\nこのまま公開すると、中継サーバーを通過した人は誰でもそのログインを試せます。\nその方法を無効にするか（PasswordAuthentication no、KbdInteractiveAuthentication no）、鍵だけを受け付ける sshd を --to で指定してください。\nこのままでよい場合は --allow-password を付けてください",
	"service is for Linux, macOS and Windows; on this system run  nlink serve  yourself": "service は、Linux と macOS と Windows に対応しています。この OS では nlink serve を直接実行してください",
	"serving. It starts again by itself; see  nlink service status":                      "接続の受け付けを開始しました。再起動後も自動で開始します。状態は nlink service status で確認できます",
	"note: %v": "注意: %s",
	"removed. This machine is no longer reachable through the relay.\nKeys and settings are still in %s": "削除しました。中継サーバー経由でこのマシンに接続できなくなりました。\n鍵と設定は %s に残っています",
	"port %d is taken on this machine; pick another with --port":                                         "ポート %s は使用中です。--port で別のポートを指定してください",
	"%s is not an ssh public key":                                   "%s は SSH の公開鍵ではありません",
	"--own-sshd needs --key <file>: the public key that may log in": "--own-sshd には --key <ファイル> が必要です（ログインを許可する公開鍵）",

	// the switch
	"it did not open: see  nlink service status":                                        "受け付けを開始できませんでした。nlink service status を確認してください",
	"it may still be open: see  nlink service status":                                   "まだ受け付けている可能性があります。nlink service status を確認してください",
	"%s is run on the machine to be reached (Linux, a Mac or Windows)":                  "%s は、接続先のマシン（Linux・Mac・Windows）で実行するコマンドです",
	"this machine has no switch: it is always open.  nlink add --switch  gives it one":  "このマシンは、つねに接続を受け付ける設定です。切り替えられるようにするには、nlink add --switch で追加し直してください",
	"it can be open for 1m to %s":                                                       "指定できる時間は、1m（1 分）から %s までです",
	"this login came through the relay; the switch is for those who are at the machine": "中継サーバー経由でログインしています。受け付けの開始は、マシン側でのみ行えます",
	"closed":                  "接続を受け付けていません",
	"open until %s":           "%s まで接続を受け付けています",
	"always open (no switch)": "つねに接続を受け付けています",
	"open, though it should be closed: something else started it. To close it now:  nlink close": "受け付けを止めた状態のはずですが、動作しています。ほかから開始された可能性があります。止めるには:  nlink close",
	"still running in berthd: %s":    "berthd で実行中: %s",
	"%s  opened until %s":            "%s  受け付け開始（%s まで）",
	"%s  closed by itself":           "%s  受け付け終了（時間切れ）",
	"%s  closed":                     "%s  受け付け終了",
	"%s  login  %v":                  "%s  ログイン  %s",
	"%s  logout  %v":                 "%s  ログアウト  %s",
	"%s  refused  %v":                "%s  拒否  %s",
	"%s, direct":                     "%s（直接接続）",
	"%v  (%v)":                       "%s  （%s）",
	"the direct connection was lost": "直接接続が切れました",
	"nlink was stopped":              "nlink が終了しました",

	// the browser, and the page
	"Done. You can close this page.": "完了しました。このページは閉じてかまいません。",
	"It did not work: %v":            "完了できませんでした: %s",
	"that question is over":          "この入力は受付を終了しました",

	// options
	"Usage of %s:":                                        "%s のオプション:",
	"%v (default %s)":                                     "%s（既定値: %s）",
	"flag provided but not defined: %s":                   "このオプションはありません: %s",
	"flag needs an argument: %s":                          "オプションに値がありません: %s",
	"invalid value %q for flag %s: %v":                    "オプション %2 の値が正しくありません: %1（%3）",
	"parse error":                                         "読み取れません",
	"what you will call it (its host name, if not given)": "マシンに付ける名前（省略時はマシンのホスト名）",
	"the port of its ssh on the local network":            "同じネットワーク内での、マシンの ssh のポート",
	"closed until someone opens it on the machine itself": "マシン側で開くまで、接続を受け付けない",
	"reachable all the time (this is so for a new machine, if neither is given)": "つねに接続を受け付ける（新しいマシンで、どちらも省略した場合の設定）",
	"the nlink program for that machine, if it is not next to this one":          "マシンに入れる nlink のファイル（この nlink と同じ場所にない場合）",
	"this is a machine to reach: make its key, ask for no token":                 "接続先のマシンとして設定する。鍵を作り、トークンは使用しない",
	"what to call the guest":                      "招待する相手の名前",
	"how long they may come in, such as 1h or 7d": "ログインできる期間。1h や 7d など",
	"the only command they may run":               "実行できるコマンドを、この 1 つに限定する",
	"a command that is run on the machine when they join, to show them what it prints": "参加したときにマシンで実行し、結果を相手に表示するコマンド",
	"what you will call the machine":                                               "マシンに付ける名前",
	"the relay it is for":                                                          "使用する中継サーバー",
	"serve even though the sshd accepts passwords":                                 "sshd がパスワードを受け付ける設定でも、接続を受け付ける",
	"the sshd to hand callers to":                                                  "接続を渡す sshd",
	"also run a key-only sshd on 127.0.0.1 and serve that":                         "鍵だけを受け付ける sshd を 127.0.0.1 で動かし、それを使用する",
	"with --own-sshd: the port it listens on (a free one from 2222, if not given)": "--own-sshd の場合: 使用するポート（省略時は 2222 以降の空きポート）",
	"with --own-sshd: a file with the public keys that may log in":                 "--own-sshd の場合: ログインを許可する公開鍵のファイル",
	"how long, such as 30m or 8h":                                                  "受け付ける時間。30m や 8h など",
	"for programs":                                                                 "プログラム用の形式で表示する",
}
