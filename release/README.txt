NaviiTunnel（テスト版）

外出先から、家やオフィスの Windows・Mac・Linux に SSH で入る道具です。ルーターの設定も VPN も要りません。


要るもの

- 入る側: Windows / Mac / Linux の PC。ssh コマンドを使います（Windows と Mac には最初から入っています）
- 入る先: Windows 11 か、Mac か、systemd と sshd が動く Linux
- Google か Apple のアカウント。Apple では「メールを非公開」を選ばないでください


はじめ方

1. この中のファイルは、全部同じフォルダに置いたまま使います。端末でそのフォルダを開きます。
   Windows では  .\nlink.exe 、Mac と Linux では  ./nlink  と打ちます。以下では nlink と書きます。

2. ログインします。ブラウザが開きます。

     nlink login

3. 入る先を登録します。home は好きな名前です。

     nlink add --name home

   表示されたコマンドを、入る先のマシンで 1 回だけ実行します。

   SSH で入れる Linux や Mac なら、同じネットワークから次の 1 行でも登録できます。
   （Mac では、先に「一般 > 共有 > リモートログイン」をオンにします）

     nlink add ユーザー名@192.168.1.20 --name home

   このとき SSH の鍵を作り、パスフレーズを決めます。
   PC を変えたら、その PC でも 2 と 3 をします。

   2 と 3 は、ブラウザの画面でもできます。次を実行すると開きます。

     nlink config

4. あとはどこからでも入れます。

     nlink home


ふだんは閉じておきたいとき

3 で --switch を付けると、入る先で開けたときだけ入れます。

     ~/.nlink/bin/nlink open --for 1h


（--switch は、入る先が Linux のときだけ使えます）


入る先が Windows か Mac のとき

入れるのは、起きていて、画面にログインしている間です。スリープしない設定にしてください。


やめるとき

     （入る先で）  ~/.nlink/bin/nlink service uninstall
     nlink forget home
     nlink account delete

入る先の ~/.nlink には、鍵と、いつ誰が入ったかの記録が残ります。要らなければ消してください。


サーバに残るもの

- 中継: アカウントの ID、PC の名前と公開鍵、登録した機器と招待した人の名前と ID、今月の通信量の合計
- ログインの仕組み（Google の Firebase）: メールアドレスなど、ログインの情報
- SSH の中身は、どちらからも読めません。SSH の秘密鍵は PC から出ません

くわしくは  https://tunnel.navii.online/privacy  （利用規約は  https://tunnel.navii.online/terms ）


うまくいかないときは、出た文をそのまま、このフォルダの VERSION.txt と一緒に送ってください。


許諾

NaviiTunnel の許諾は LICENSE.txt（BSD 3-Clause）、使っている部品の許諾は THIRD-PARTY-NOTICES.txt にあります。
nlink licenses でも読めます。
