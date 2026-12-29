<p align="center">
  <img src="assets/naviitunnel-icon.svg" width="128" alt="NaviiTunnel: つながった 2 つの輪">
</p>

# NaviiTunnel (beta) — 外出先から自宅のマシンに SSH 接続

[English](README.md)

**自宅の Windows・Mac・Linux に、どのネットワークからでもログインできます。**

ルーターのポート開放も VPN の設定も不要です。コマンドは `nlink` で、Windows・macOS・Linux で動作します。

```console
$ nlink home
── home ──
admin@home:~$
```

## インストール

macOS・Linux:

```sh
curl -fsSL https://tunnel.navii.online/install | sh
```

Windows（PowerShell）:

```powershell
iex "& { $(irm https://tunnel.navii.online/install.ps1) }"
```

`~/.nlink/bin` に 1 つのプログラムが入ります。管理者権限は不要です。

## はじめかた

```sh
nlink config
```

ブラウザで設定画面が開きます。ログインとマシンの追加は、この画面で行えます。

<p align="center">
  <img src="assets/config-page.ja.png" width="640" alt="nlink config の設定画面。アカウント、登録済みのマシン、マシンの追加">
</p>

1. **ログイン**: Google または Apple アカウントでログインします。
2. **マシンの追加**: 「コードで追加」で表示されるコマンドを、追加するマシンで 1 回実行します。`nlink` のインストールと登録が行われます。
3. **接続**: どこからでも `nlink home` で接続できます。

設定画面は `nlink` 自身がこの PC だけに表示し、閉じると終了します。

ターミナルでも同じ操作ができます。

```sh
nlink login
nlink add --name home      # 追加するマシンで実行するコマンドを表示する
nlink home
```

SSH でログインできる Linux や Mac は、同じネットワークからアドレスを指定して追加することもできます（設定画面では「SSH で追加」）。マシン側での操作は不要です。

```sh
nlink add admin@192.168.1.20 --name home
```

別の PC でも使用する場合は、設定画面の「自分の別の PC」でコードを作成し、その PC の `nlink config` で入力します。マシンと同じネットワークにいる必要はありません。

## 動作環境

| | |
| :--- | :--- |
| 接続元の PC | Windows・macOS・Linux（`ssh` クライアントが必要） |
| 接続先のマシン | Windows 11、Mac、または systemd と SSH サーバーが動作する Linux（x86_64 / arm64） |

接続先のマシンに管理者権限（root）は不要です。再起動後も動作を続けるために `sudo` のコマンドが 1 つ必要な場合は、`nlink add` が案内します。

接続先が Windows の場合は、次の点に注意してください。

- 「コードで追加」（`nlink add --name NAME`）で追加します。
- 接続できるのは、PC がスリープしておらず、Windows にサインインしている間です。
- SSH サーバーの設定は不要です。インストールされていない場合は、`nlink` が Microsoft の配布元から OpenSSH をダウンロードして使用します。
- 空白を含むユーザー名では使用できません。
- `--keep` と `--switch`（後述）は使用できません。

接続先が Mac の場合は、次の点に注意してください。

- 「SSH で追加」を使用する場合は、先に Mac の「システム設定」→「一般」→「共有」で「リモートログイン」をオンにします。
- 接続できるのは、Mac がスリープしておらず、画面にログインしている間です。
- `--switch`（後述）は使用できません。

## コマンド

| コマンド | 説明 |
| :--- | :--- |
| `nlink config` | ブラウザの設定画面で、ログイン、マシンの追加、一覧の確認を行う |
| `nlink login` / `nlink logout` | この PC をアカウントに追加する / 外す |
| `nlink add --name NAME` | マシンを追加する。追加するマシンで実行するコマンドが表示される |
| `nlink add USER@ADDRESS --name NAME` | SSH でログインできる Linux や Mac を追加する。`USER@ADDRESS` は `ssh` での指定と同じ |
| `nlink NAME` | マシンにログインする |
| `nlink NAME COMMAND` | マシンでコマンドを 1 つ実行する |
| `nlink NAME --keep` | 接続が切れても続くシェルにログインする（後述） |
| `nlink list` | マシンの一覧を表示する |
| `nlink forget NAME` | マシンの登録を外し、接続を切断する |
| `nlink pcs` | アカウントの PC の一覧を表示する |
| `nlink update` | nlink を最新のバージョンに更新する（この PC と、すべてのマシン）。接続中の場合は切断される |
| `nlink usage` | 今月、中継サーバーを通った通信量と上限を表示する |
| `nlink help` | よく使うコマンドを表示する。`nlink help all` ですべて表示する |

OS の言語が日本語の場合、ターミナルには日本語で表示されます。環境変数 `NLINK_LANG=en` で英語に切り替わります。ファイルやパイプへの出力は、つねに英語です。

### 接続が切れても続くシェル

`nlink home --keep` は、接続が切れると自動的に再接続し、同じ画面に戻ります。接続先のマシンに [berthd](https://github.com/takakix2/berthd) が必要です。`exit` でシェルを終了し、`berth detach` でシェルを残したまま切断します。

### グループで使用する

家族や職場の人をメンバーに追加すると、それぞれ自分のアカウントで、グループのすべてのマシンにログインできます。人数は 6 人までです。

<p align="center">
  <img src="assets/members.ja.png" width="640" alt="設定画面のメンバー欄。メンバーの一覧と、メンバーの招待">
</p>

設定画面の「メンバー」で招待コードを作成し、相手に送ります。相手は自分の PC の `nlink config` でコードを入力します。最初の人を招待するとグループができ、招待した人が管理者になります。管理者は何人でも設定できます。

メンバーを外すと、その人はすべてのマシンにログインできなくなり、接続中の場合は切断されます。

ターミナルでは `nlink members` を使用します。

### 1 台だけに招待する

```sh
nlink invite home --name alice --for 7d
```

相手に送る 1 行が表示されます。相手はその 1 行を実行すると、アカウントなしで `home` にログインできます。使用できるのは 1 時間以内に 1 回だけで、最初に使用した人に有効です。

| コマンド | 説明 |
| :--- | :--- |
| `nlink guests home` | 招待した人の一覧を表示する |
| `nlink guests home forget alice` | 招待を取り消し、接続を切断する |
| `nlink invite home --command '/path/x'` | 招待した人が実行できるコマンドを 1 つに限定する |

### 普段は接続を受け付けないマシン

他の人の場所に置く Linux マシンなどは、`--switch` を付けて追加します。マシン側で開くまで、接続を受け付けません。

```sh
nlink open      # 8 時間受け付ける。--for 30m のように変更できる
nlink close     # 受け付けを終了し、接続中の人も切断する
nlink status    # 受け付けの状態と、ログインの記録を表示する
```

時間になると自動的に閉じます。再起動しても延長されません。

## 仕組み

```
接続元の PC                 中継サーバー               接続先のマシン
nlink home
  └ ssh ──────────────────▶  ◀────────────────────── nlink serve
                                                        └▶ SSH サーバー
```

接続元も接続先も、自分から中継サーバーに接続します。そのため、ポート開放も固定 IP アドレスも不要です。SSH の暗号化は両端の間で行われ、中継サーバーが内容を読むことはできません。

両端が直接通信できる場合は、自動的に中継サーバーを通らない接続に切り替わります。このとき、両端は中継サーバーと Cloudflare の STUN サーバーを通じて、お互いのインターネット上のアドレスを知ります。招待した人に、ネットワーク内のアドレスは伝わりません。どちらかで `NLINK_DIRECT=off` を設定すると、直接の接続を無効にできます。

中継サーバーは Navii Labs が運営するサービスで、ソースコードはこのリポジトリに含まれません。[利用規約](https://tunnel.navii.online/terms)と[プライバシーポリシー](https://tunnel.navii.online/privacy)をご覧ください。

## 安全性

- マシンのホスト鍵と SSH の鍵は、追加するときに一度だけ交換し、以後は交換したホスト鍵だけを受け入れます。交換は、SSH ログインの中で行うか（SSH で追加）、コードで暗号化して中継サーバー経由で行います（コードで追加）。中継サーバーはコードを受け取らず、内容を読むこともできません。
- 接続先のマシンでは、`nlink` 専用の SSH サーバーが 127.0.0.1 だけで動作します。ログインは鍵のみで、パスワードは受け付けません。
- 秘密鍵は、作成したコンピュータの外に出ません。
- 中継サーバー経由でログインした状態では、`nlink add` は実行できません。
- マシンや PC が盗まれた場合は、`nlink forget` または `nlink pcs forget` で登録を外すと、接続も切断されます。ほかのマシンや PC には影響しません。
- 招待した人は、`--command` を指定しない限り、マシン上で招待した側と同じ操作ができます。

## ビルド

Go 1.26 以降が必要です。

```sh
./build.sh      # dist/ に出力される。中のファイルは同じフォルダに置いて使用する
go test .
```

## ライセンス

[BSD 3-Clause](LICENSE)。使用しているコンポーネントは [THIRD-PARTY-NOTICES.txt](THIRD-PARTY-NOTICES.txt) に記載しています。`nlink licenses` で両方を表示できます。
