package main

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"
)

func TestCodesAreReadTheWayPeopleWriteThem(t *testing.T) {
	for s, want := range map[string]string{
		"K7QM2-9XH4T-RW6PD-3VJ8N":        "K7QM29XH4TRW6PD3VJ8N",
		" k7qm2 9xh4t rw6pd 3vj8n\r\n":   "K7QM29XH4TRW6PD3VJ8N",
		"oOiIl-00000-00000-00000":        "00111000000000000000",
		"K7QM2-9XH4T-RW6PD-3VJ8":         "",
		"K7QM2-9XH4T-RW6PD-3VJ8N2":       "",
		"K7QM2-9XH4T-RW6PD-3VJ8U":        "",
		"nlink-invite1.eyJyZWxheSI6Imh0": "",
		"":                               "",
	} {
		if got, err := plainCode(s); got != want || (err == nil) != (want != "") {
			t.Errorf("%q: %q %v", s, got, err)
		}
	}
	seen := map[string]bool{}
	for range 100 {
		code := newCode()
		if _, err := plainCode(code); err != nil || len(code) != 23 || seen[code] {
			t.Fatalf("%q %v", code, err)
		}
		seen[code] = true
	}
}

func TestTheRelayCanNeitherReadNorChangeAnInvitation(t *testing.T) {
	kept := map[string]string{} // as the relay has it: by id
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		id := r.URL.Query().Get("id")
		if r.Method == http.MethodPut {
			b, _ := io.ReadAll(r.Body)
			kept[id] = string(b)
			w.WriteHeader(http.StatusNoContent)
		} else if kept[id] == "" {
			http.NotFound(w, r)
		} else {
			io.WriteString(w, kept[id])
		}
	}))
	defer srv.Close()
	c := config{Relay: srv.URL, Token: "x"}
	i := testInvitation(t)
	code, other := newCode(), newCode()
	for _, each := range []string{code, other} {
		if err := c.leave(t.Context(), each, i, time.Now().Add(time.Hour)); err != nil {
			t.Fatal(err)
		}
	}
	got, err := fetchInvitation(t.Context(), srv.URL, strings.ToLower(code))
	if err != nil || got.ID != i.ID || got.HostKey != i.HostKey {
		t.Fatalf("%+v %v", got, err)
	}
	if len(kept) != 2 {
		t.Fatalf("%d letters", len(kept))
	}
	var ids []string
	for id, body := range kept {
		ids = append(ids, id)
		plain, _ := plainCode(code)
		for _, secret := range []string{plain, code, i.ID, i.User, i.HostKey} {
			if strings.Contains(id+body, secret) {
				t.Errorf("the relay sees %q", secret)
			}
		}
		if len(body) > 4096 {
			t.Errorf("%d bytes are more than the relay takes", len(body))
		}
	}
	// Another one in its place, or one that is damaged.
	kept[ids[0]], kept[ids[1]] = kept[ids[1]], kept[ids[0]]
	if _, err := fetchInvitation(t.Context(), srv.URL, code); err == nil {
		t.Error("took another invitation")
	}
	b, _ := json.Marshal(letter{"AAAA"})
	kept[ids[0]], kept[ids[1]] = string(b), string(b)
	if _, err := fetchInvitation(t.Context(), srv.URL, code); err == nil {
		t.Error("took a damaged one")
	}
	if _, err := fetchInvitation(t.Context(), srv.URL, newCode()); err == nil || !strings.Contains(err.Error(), "no such invitation") {
		t.Errorf("got %v", err)
	}
}

func TestTheOwnerIsGivenOneLineToSend(t *testing.T) {
	gives := true
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if !gives {
			http.NotFound(w, r)
			return
		}
		io.WriteString(w, "#!/bin/sh\n")
	}))
	defer srv.Close()
	i, code := testInvitation(t), newCode()
	for _, c := range []struct {
		gives bool
		want  string
	}{
		{true, "curl -fsSL " + srv.URL + "/join | sh -s -- " + code + "\n"},
		{false, "nlink join " + code + " --relay " + srv.URL + "\n"},
	} {
		gives = c.gives
		var out, say strings.Builder
		tellInvitation(t.Context(), config{Relay: srv.URL}, inviteOptions{machine: "box", guest: "alice"}, i, code, time.Now(), &out, &say)
		if out.String() != c.want {
			t.Errorf("got %q", out.String())
		}
		t.Logf("%s%s", say.String(), out.String())
	}
	if got := joinCommand(hostedRelay, code); got != "nlink join "+code {
		t.Error(got)
	}
}

func TestOnlyALoginThatIsRefusedMeansUsed(t *testing.T) {
	for _, why := range []string{"ssh: handshake failed: ssh: host key mismatch", "box did not answer in 15s"} {
		if err := notAccepted(errors.New(why)); errors.Is(err, errInvitationUsed) || !strings.Contains(err.Error(), why) {
			t.Errorf("%s became: %v", why, err)
		}
	}
}

// fetchInvitation is what join does for an invitation to one machine.
func fetchInvitation(ctx context.Context, relay, code string) (invitation, error) {
	text, err := fetchText(ctx, relay, code)
	if err != nil {
		return invitation{}, err
	}
	return readInvitation(text)
}
