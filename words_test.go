package main

import (
	"bytes"
	"go/ast"
	"go/parser"
	"go/token"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"testing"
	"time"
)

// literals are the strings of the source, those joined by + as one, without the space around them.
func literals(t *testing.T) map[string]string {
	found := map[string]string{}
	paths, _ := filepath.Glob("*.go")
	for _, path := range paths {
		if strings.HasSuffix(path, "_test.go") || path == "words_ja.go" {
			continue
		}
		set := token.NewFileSet()
		f, err := parser.ParseFile(set, path, nil, 0)
		if err != nil {
			t.Fatal(err)
		}
		ast.Inspect(f, func(n ast.Node) bool {
			if e, ok := n.(ast.Expr); ok {
				if s, ok := constant(e); ok {
					found[strings.TrimPrefix(strings.TrimSpace(s), "%w: ")] = set.Position(n.Pos()).String()
				}
			}
			return true
		})
	}
	return found
}

func constant(e ast.Expr) (string, bool) {
	switch e := e.(type) {
	case *ast.BasicLit:
		s, err := strconv.Unquote(e.Value)
		return s, err == nil && e.Kind == token.STRING
	case *ast.BinaryExpr:
		a, aok := constant(e.X)
		b, bok := constant(e.Y)
		return a + b, aok && bok && e.Op == token.ADD
	}
	return "", false
}

// Put together from pieces.
var elsewhere = map[string]bool{
	"%s  (you are a guest, until %s)": true, "%s  (not in your account)": true, "%s  (in your account: %s)": true,
	"%s  (not from this computer: add it on its network first)": true,
	"%s  opened until %s": true, "%s  closed by itself": true, "%s  closed": true, "%s  login  %v": true,
	"%s  logout  %v": true, "%s  refused  %v": true, "%s, direct": true, "%v  (%v)": true,
	"With nlink there already:  %s":                 true,
	"In PowerShell on Windows, this instead:\n\n%s": true,
	"usage: nlink join CODE [--name NAME] [--relay URL]   (- reads it from stdin; or set NLINK_INVITE)":     true,
	"To let you in, someone there has to open it:\n\n  ~/.nlink/bin/nlink open\n\n%v":                       true,
	"To keep it running after a reboot, run this once on that machine:\n\n  sudo loginctl enable-linger %s": true,
	"unexpected reply": true,
	"%s administrator": true, "%s member": true, "%s administrator  (you)": true, "%s member  (you)": true,
	"%s  added %s  (not in the group: nlink pcs invite)": true,
	"this one": true,
	// package flag
	"Usage of %s:": true, "%v (default %s)": true, "flag provided but not defined: %s": true, "parse error": true,
	"flag needs an argument: %s": true, "invalid value %q for flag %s: %v": true,
}

// What the relay says. Its source is not everywhere this one is.
var relaySays = []string{
	"too many new accounts today; try again tomorrow",
	"this address is not invited yet",
	"the login is old: log in again",
	"the address is not verified",
	"the machine's proof is wrong or old",
	"there is a letter already",
	"the account could not be deleted; try again",
	"log in with Google or Apple",
	"too many new accounts for this address this month; try again next month",
	"that is a different account",
	"you are in a group already: leave it first",
	"you have machines of your own: use another account",
	"the permit is over, or was used",
	"there are others in the group",
	"leave the group first",
	"the group is full",
}

func TestEveryTranslationIsOfSomethingSaid(t *testing.T) {
	said := literals(t)
	worker, err := os.ReadFile("relay/worker.ts")
	for _, more := range []string{"relay/auth.ts", "relay/group.ts"} {
		b, _ := os.ReadFile(more)
		worker = append(worker, b...)
	}
	for _, english := range relaySays {
		if err == nil && !bytes.Contains(worker, []byte(`"`+english+`"`)) {
			t.Errorf("the relay does not say %q", english)
		}
	}
	for english, ja := range inJapaneseWords {
		if strings.TrimSpace(english) != english {
			t.Errorf("%q is looked up without the space around it", english)
		}
		if said[english] == "" && english != usage && english != shortUsage && !elsewhere[english] && !slices.Contains(relaySays, english) {
			t.Errorf("nothing says %q", english)
		}
		if a, b := len(verb.FindAllString(english, -1)), len(numbered.FindAllString(ja, -1)); a != b {
			t.Errorf("%q has %d verbs, its translation %d", english, a, b)
		}
	}
}

func TestJapanese(t *testing.T) {
	at := time.Date(2027, 1, 2, 3, 4, 0, 0, time.Local)
	for english, ja := range map[string]string{
		"": "", "\n": "\n", "Linux box 7.0\n": "Linux box 7.0\n",
		"nlink: this computer is not logged in\n": "nlink: この PC はログインしていません\n",
		"Passphrase: ":                           "パスフレーズ: ",
		"  bob                  member  (you)\n": "  bob                  メンバー  （自分）\n",
		"  boss                 administrator\n": "  boss                 管理者\n",
		"All members of the group can log in to all of these:\n\n  db01\n  web01\n":                             "グループのメンバーは、次のすべてのマシンにログインできるようになります。\n\n  db01\n  web01\n",
		"nlink: can't reach box: it is off, offline, or closed\n":                                               "nlink: box に接続できません。電源が切れているか、オフラインか、接続を受け付けていません\n",
		"nlink: could not add box: relay: not your machine (403 Forbidden)":                                     "nlink: box を追加できませんでした: 中継サーバーの応答: このアカウントのマシンではありません (403 Forbidden)",
		"nlink: " + errUnauthorized.Error():                                                                     "nlink: 接続を受け付けられません: 中継サーバーがトークンを受け付けませんでした。もう一度 nlink setup を実行してください",
		"it stopped answering\nssh: something of its own":                                                       "マシンからの応答がなくなりました\nssh: something of its own",
		"  " + event{At: at, What: "login", By: "pc", Direct: true, Why: errDirectLost.Error()}.String() + "\n": "  2027-01-02 03:04  ログイン  pc（直接接続）  （直接接続が切れました）\n",
		"  " + event{At: at, What: "closed", By: "time"}.String():                                               "  2027-01-02 03:04  受け付け終了（時間切れ）",
		known{Name: "box", Guest: "2027-01-02 03:04"}.String():                                                  "box  （招待されています。2027-01-02 03:04 まで）",
		"  -switch\n    \tclosed until someone opens it on the machine itself\n":                                "  -switch\n    \tマシン側で開くまで、接続を受け付けない\n",
		"home                 0a1b2c3d  added 2027-01-02  (this one)\n":                                         "home                 0a1b2c3d  追加 2027-01-02  （この PC）\n",
		"  -for string\n    \thow long they may come in, such as 1h or 7d (default \"1h\")\n":                   "  -for string\n    \tログインできる期間。1h や 7d など（既定値: \"1h\"）\n",
	} {
		if got := japanese(english); got != ja {
			t.Errorf("%q\n got %q\nwant %q", english, got, ja)
		}
	}
}

func TestIsJapanese(t *testing.T) {
	for language, want := range map[string]bool{"ja": true, "ja_JP.UTF-8": true, "ja-JP": true, "ja,en;q=0.5": true, "": false, "C.UTF-8": false, "en,ja;q=0.5": false, "jam": false} {
		if isJapanese(language) != want {
			t.Errorf("%q: %v", language, !want)
		}
	}
}
