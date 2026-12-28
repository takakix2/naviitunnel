package main

// The code that stands for an invitation: short enough to read out, and saying nothing by itself. Two values are made
// from it. One is the name under which the relay keeps the invitation, the other the key it is encrypted with. The
// relay sees the first and cannot get from it to the code, which has 100 random bits.

import (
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

func fromCode(code, what string) []byte {
	b, err := hkdf.Key(sha256.New, []byte(code), nil, "naviilink invitation v1 "+what, 32)
	if err != nil {
		panic(err) // only for lengths that are not ours
	}
	return b
}

func codeCipher(code string) cipher.AEAD {
	block, err := aes.NewCipher(fromCode(code, "key"))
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

// leave puts the invitation at the relay for whoever has the code.
func (c config) leave(ctx context.Context, code string, i invitation, until time.Time) error {
	code, err := plainCode(code)
	if err != nil {
		return err
	}
	text, err := json.Marshal(i)
	if err != nil {
		return err
	}
	b, err := json.Marshal(letter{base64.StdEncoding.EncodeToString(codeCipher(code).Seal(nil, nil, text, nil))})
	if err != nil {
		return err
	}
	q := url.Values{"id": {hex.EncodeToString(fromCode(code, "name"))}, "until": {strconv.FormatInt(until.UnixMilli(), 10)}}
	return c.call(ctx, http.MethodPut, "/letter?"+q.Encode(), b, nil)
}

// fetchInvitation gets what the code stands for.
func fetchInvitation(ctx context.Context, relay, code string) (invitation, error) {
	var none invitation
	code, err := plainCode(code)
	if err != nil {
		return none, err
	}
	relay, err = checkRelayURL(relay)
	if err != nil {
		return none, err
	}
	ctx, cancel := context.WithTimeout(ctx, 20*time.Second)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, relay+"/letter?id="+hex.EncodeToString(fromCode(code, "name")), nil)
	if err != nil {
		return none, err
	}
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		return none, fmt.Errorf("cannot reach the relay: %w", errors.Unwrap(err)) // without the URL
	}
	defer res.Body.Close()
	switch res.StatusCode {
	case http.StatusOK:
	case http.StatusNotFound:
		return none, errors.New("there is no such invitation: it is mistyped, or its hour is over. Ask for a new one")
	default:
		return none, fmt.Errorf("relay: %s", res.Status)
	}
	var l letter
	if err := json.NewDecoder(http.MaxBytesReader(nil, res.Body, 16<<10)).Decode(&l); err != nil {
		return none, errors.New("relay: unexpected reply")
	}
	box, err := base64.StdEncoding.DecodeString(l.Box)
	if err != nil {
		return none, errors.New("relay: unexpected reply")
	}
	text, err := codeCipher(code).Open(nil, nil, box, nil)
	if err != nil {
		return none, errors.New("what the relay has under that code was not made with it")
	}
	return readInvitation(text)
}
