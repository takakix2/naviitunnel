package main

import (
	"cmp"
	"flag"
	"io"
	"os"
	"regexp"
	"slices"
	"strings"
	"sync"

	"golang.org/x/term"
)

// This program says things in English. On the way to a person's screen they become Japanese if that is the language
// there, by the list in words_ja.go. What goes to a file, a pipe or a log stays as it is, for programs to read.

// Where to print what people read. What programs read goes to os.Stdout.
var stdout, stderr io.Writer = os.Stdout, os.Stderr

// speakTheirLanguage is called once, before anything is printed.
func speakTheirLanguage() {
	language := cmp.Or(os.Getenv("NLINK_LANG"), os.Getenv("LC_ALL"), os.Getenv("LC_MESSAGES"), os.Getenv("LANG"))
	if language == "" {
		language = systemLanguage()
	}
	if !isJapanese(language) {
		return
	}
	if term.IsTerminal(int(os.Stdout.Fd())) {
		stdout = inJapanese{os.Stdout}
	}
	if term.IsTerminal(int(os.Stderr.Fd())) {
		stderr = inJapanese{os.Stderr}
	}
}

func newFlags(command string) *flag.FlagSet {
	fs := flag.NewFlagSet(command, flag.ContinueOnError)
	fs.SetOutput(stderr)
	return fs
}

func isJapanese(language string) bool {
	language, _, _ = strings.Cut(strings.ToLower(language), ",")
	return language == "ja" || strings.HasPrefix(language, "ja-") || strings.HasPrefix(language, "ja_")
}

// inJapanese translates what is written to it. It looks at one Write at a time, so a message must be one.
type inJapanese struct{ io.Writer }

func (w inJapanese) Write(b []byte) (int, error) {
	if _, err := io.WriteString(w.Writer, japanese(string(b))); err != nil {
		return 0, err
	}
	return len(b), nil
}

type phrase struct {
	english *regexp.Regexp
	verbs   []byte
	ja      string
	size    int // of what is not a verb
}

var verb = regexp.MustCompile(`%[-0-9.]*[a-z]`)

var phrases = sync.OnceValue(func() (all []phrase) {
	for english, ja := range inJapaneseWords {
		p := phrase{ja: ja}
		pattern, at := "(?s)^", 0
		for _, v := range verb.FindAllStringIndex(english, -1) {
			pattern += regexp.QuoteMeta(english[at:v[0]])
			p.size += v[0] - at
			at = v[1]
			kind := english[at-1]
			p.verbs = append(p.verbs, kind)
			switch {
			case kind == 'd':
				pattern += `(-?\d+)`
			case kind == 'q':
				pattern += `("[^\n]*?")`
			case kind == 's' && !strings.HasSuffix(english[:v[0]], "\n"):
				pattern += `([^\n]*?)`
			default: // another message, or a text of its own below ours
				pattern += "(.*?)"
			}
		}
		p.size += len(english) - at
		p.english = regexp.MustCompile(pattern + regexp.QuoteMeta(english[at:]) + "$")
		all = append(all, p)
	}
	// The one that says the most itself fits best.
	slices.SortFunc(all, func(a, b phrase) int { return cmp.Or(b.size-a.size, strings.Compare(a.ja, b.ja)) })
	return all
})

// japanese gives text back as it is where the list has nothing for it.
func japanese(text string) string {
	inner := strings.TrimSpace(text)
	if inner == "" {
		return text
	}
	at := strings.Index(text, inner)
	return text[:at] + translate(inner) + text[at+len(inner):]
}

func translate(text string) string {
	if ja, ok := inJapaneseWords[text]; ok {
		return ja
	}
	for _, p := range phrases() {
		if len(p.verbs) == 0 {
			continue
		}
		m := p.english.FindStringSubmatch(text)
		if m == nil {
			continue
		}
		n := 0
		return numbered.ReplaceAllStringFunc(p.ja, func(s string) string {
			i := n
			if s != "%s" { // as in %2
				i = int(s[1] - '1')
			}
			n++
			if v := p.verbs[i]; v == 'w' || v == 'v' { // another message
				return japanese(m[i+1])
			}
			return m[i+1]
		})
	}
	// "NAME: message"
	if before, after, ok := strings.Cut(text, ": "); ok {
		if ja := japanese(after); ja != after {
			return japanese(before) + ": " + ja
		}
	}
	// A message of ours, and then what another program said.
	if first, rest, ok := strings.Cut(text, "\n"); ok {
		return japanese(first) + "\n" + japanese(rest)
	}
	return text
}

var numbered = regexp.MustCompile(`%(s|[1-9])`)
