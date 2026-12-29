package main

import (
	"bytes"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestOneAnswerToALetter(t *testing.T) {
	kept := map[string]string{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		at := r.URL.Path + r.URL.Query().Get("id")
		switch {
		case r.Method == http.MethodPut && kept[at] != "":
			w.WriteHeader(http.StatusConflict)
		case r.Method == http.MethodPut:
			b, _ := io.ReadAll(r.Body)
			kept[at] = string(b)
			w.WriteHeader(http.StatusNoContent)
		case kept[at] == "":
			http.NotFound(w, r)
		default:
			io.WriteString(w, kept[at])
		}
	}))
	defer srv.Close()
	c, code := config{Relay: srv.URL, Token: "x"}, newCode()
	ask := toAdd{Add: addRequest{Relay: srv.URL, Key: "ssh-ed25519 AAAA"}, From: "laptop"}
	if err := c.leaveAs(t.Context(), theLetter, code, ask, time.Now().Add(time.Minute), true); err != nil {
		t.Fatal(err)
	}

	var said bytes.Buffer
	if canBeReached() {
		err := becomeMachine(t.Context(), srv.URL, code, ask, false, strings.NewReader("n\n"), &said)
		if !errors.Is(err, errNothingDone) || !strings.Contains(said.String(), `"laptop"`) || len(kept) != 1 {
			t.Fatalf("%v %q %d", err, said.String(), len(kept))
		}
		if err := becomeMachine(t.Context(), "https://other.example", code, ask, true, nil, &said); err == nil {
			t.Fatal("a code for another relay was taken")
		}
	}

	if _, err := waitFor(t.Context(), srv.URL, code, itsAnswer, 50*time.Millisecond, 10*time.Millisecond); err == nil {
		t.Fatal("an answer nobody gave")
	}
	if err := leaveAnswer(t.Context(), srv.URL, code, added{Host: "first"}); err != nil {
		t.Fatal(err)
	}
	if err := leaveAnswer(t.Context(), srv.URL, code, added{Host: "second"}); err == nil {
		t.Fatal("two answers")
	}
	text, err := waitFor(t.Context(), srv.URL, code, itsAnswer, time.Second, 10*time.Millisecond)
	var got added
	if err != nil || json.Unmarshal(text, &got) != nil || got.Host != "first" {
		t.Fatalf("%s %v", text, err)
	}
	for at, body := range kept {
		if strings.Contains(at+body, "first") || strings.Contains(at+body, "laptop") {
			t.Error("the relay can read it")
		}
	}
}

func TestWhoAsksHasAPlainName(t *testing.T) {
	for from, want := range map[string]bool{"laptop": true, "": false, "a\x1b[2J": false} {
		b, _ := json.Marshal(toAdd{Add: addRequest{Key: "k"}, From: from})
		if _, ok := readToAdd(b); ok != want {
			t.Errorf("%q: %v", from, ok)
		}
	}
	if _, ok := readToAdd([]byte(`{"id":"x","user":"u"}`)); ok {
		t.Error("an invitation was taken for it")
	}
}
