package main

// The code that stands for an invitation: short enough to read out, and saying nothing by itself. Two values are made
// from it. One is the name under which the relay keeps the invitation, the other the key it is encrypted with. The
// relay sees the first and cannot get from it to the code, which has 100 random bits.

import (
	"bytes"
	"context"
	"crypto/aes"
	"crypto/cipher"
	"crypto/hkdf"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"
)

const (
	codeLetters = "0123456789ABCDEFGHJKMNPQRSTVWXYZ" // no I, L, O: they are read as 1 and 0; no U
	codeLength  = 20
)

// newCode returns a code as people see it, in groups of five.
func newCode() string {
	b := make([]byte, codeLength)
	rand.Read(b)
	var s strings.Builder
	for i, x := range b {
		if i > 0 && i%5 == 0 {
			s.WriteByte('-')
		}
		s.WriteByte(codeLetters[x%32])
	}
	return s.String()
}

// plainCode undoes what typing and pasting do to a code.
func plainCode(s string) (string, error) {
	s = strings.NewReplacer("-", "", " ", "", "O", "0", "I", "1", "L", "1").Replace(strings.ToUpper(strings.TrimSpace(s)))
	if len(s) != codeLength || strings.Trim(s, codeLetters) != "" {
		return "", errors.New("that is not a whole invitation: it has 20 letters and digits, as in  ABCDE-12345-FGHJK-67890")
	}
	return s, nil
}

// What lies at the relay under a code. Each has a name and a key of its own.
const (
	theLetter  = ""        // an invitation, a ticket, or what a machine to be added is asked (addcode.go)
	itsAnswer  = "answer " // the machine's; the relay keeps it with the letter, so it has no name
	lastLetter = "last "   // what the machine is told then
)

func fromCode(code, what string) []byte {
	b, err := hkdf.Key(sha256.New, []byte(code), nil, "naviilink invitation v1 "+what, 32)
	if err != nil {
		panic(err) // only for lengths that are not ours
	}
	return b
}

func codeName(code, kind string) string { return hex.EncodeToString(fromCode(code, kind+"name")) }

func codeCipher(code, kind string) cipher.AEAD {
	block, err := aes.NewCipher(fromCode(code, kind+"key"))
	if err != nil {
		panic(err)
	}
	a, err := cipher.NewGCMWithRandomNonce(block)
	if err != nil {
		panic(err)
	}
	return a
}

type letter struct {
	Box string `json:"box"`
}

func seal(code, kind string, what any) ([]byte, error) {
	text, err := json.Marshal(what)
	if err != nil {
		return nil, err
	}
	return json.Marshal(letter{base64.StdEncoding.EncodeToString(codeCipher(code, kind).Seal(nil, nil, text, nil))})
}

// leave puts what the code is to stand for at the relay: an invitation or a ticket.
func (c config) leave(ctx context.Context, code string, what any, until time.Time) error {
	return c.leaveAs(ctx, theLetter, code, what, until, false)
}

func (c config) leaveAs(ctx context.Context, kind, code string, what any, until time.Time, asks bool) error {
	code, err := plainCode(code)
	if err != nil {
		return err
	}
	b, err := seal(code, kind, what)
	if err != nil {
		return err
	}
	q := url.Values{"id": {codeName(code, kind)}, "until": {strconv.FormatInt(until.UnixMilli(), 10)}}
	if asks {
		q.Set("asks", "1")
	}
	return c.call(ctx, http.MethodPut, "/letter?"+q.Encode(), b, nil)
}

var errNoLetter = errors.New("there is no such invitation: it is mistyped, or its hour is over. Ask for a new one")

// fetchText gets what was left under a code.
func fetchText(ctx context.Context, relay, code string) ([]byte, error) {
	text, _, err := fetchKind(ctx, relay, code, theLetter)
	return text, err
}

// fetchKind also returns the relay's time. It returns errNoLetter if there is nothing yet, or no more.
func fetchKind(ctx context.Context, relay, code, kind string) (text []byte, at time.Time, err error) {
	code, err = plainCode(code)
	if err != nil {
		return nil, at, err
	}
	relay, err = checkRelayURL(relay)
	if err != nil {
		return nil, at, err
	}
	path := "/letter?id=" + codeName(code, kind)
	if kind == itsAnswer {
		path = "/answer?id=" + codeName(code, theLetter)
	}
	res, b, err := anonymous(ctx, http.MethodGet, relay+path, nil)
	if err != nil {
		return nil, at, err
	}
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return nil, at, errNoLetter
	default:
		return nil, at, fmt.Errorf("relay: %s", res.Status)
	}
	var l letter
	if err := json.Unmarshal(b, &l); err != nil {
		return nil, at, errors.New("relay: unexpected reply")
	}
	box, err := base64.StdEncoding.DecodeString(l.Box)
	if err != nil {
		return nil, at, errors.New("relay: unexpected reply")
	}
	text, err = codeCipher(code, kind).Open(nil, nil, box, nil)
	if err != nil {
		return nil, at, errors.New("what the relay has under that code was not made with it")
	}
	at, err = http.ParseTime(res.Header.Get("Date"))
	if err != nil {
		at = time.Now()
	}
	return text, at, nil
}

// leaveAnswer leaves the one answer to the letter under a code.
func leaveAnswer(ctx context.Context, relay, code string, what any) error {
	code, err := plainCode(code)
	if err != nil {
		return err
	}
	b, err := seal(code, itsAnswer, what)
	if err != nil {
		return err
	}
	res, _, err := anonymous(ctx, http.MethodPut, relay+"/answer?id="+codeName(code, theLetter), b)
	switch {
	case err != nil:
		return err
	case res.StatusCode == http.StatusNoContent:
		return nil
	case res.StatusCode == http.StatusConflict:
		return errors.New("that code has been used already. Ask for a new one")
	case res.StatusCode == http.StatusNotFound:
		return errNoLetter
	}
	return fmt.Errorf("relay: %s", res.Status)
}

// anonymous makes one request that needs no account.
func anonymous(ctx context.Context, method, address string, body []byte) (*http.Response, []byte, error) {
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, method, address, bytes.NewReader(body))
	if err != nil {
		return nil, nil, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return nil, nil, fmt.Errorf("cannot reach the relay: %w", errors.Unwrap(err)) // without the URL
	}
	defer res.Body.Close()
	b, err := io.ReadAll(io.LimitReader(res.Body, 1<<20))
	return res, b, err
}
