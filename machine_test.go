package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func tempHome(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "link.json")
	t.Setenv("NLINK_CONFIG", path)
	return path
}

func TestTheKeyIsMadeOnceAndADamagedOneIsKept(t *testing.T) {
	tempHome(t)
	if _, err := loadKey(); err == nil {
		t.Fatal("a key from nowhere")
	}
	first, err := ensureKey()
	if err != nil {
		t.Fatal(err)
	}
	again, err := ensureKey()
	if err != nil || !first.Equal(again) || !validID.MatchString(machineID(again)) {
		t.Fatalf("the id changed: %v", err)
	}
	path, _ := keyPath()
	if err := os.WriteFile(path, []byte("damaged"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureKey(); err == nil {
		t.Fatal("a damaged key was taken or replaced")
	}
	if b, _ := os.ReadFile(path); string(b) != "damaged" {
		t.Fatal("a damaged key was overwritten")
	}
}

func TestSetupForAMachineKeepsTheOwnersToken(t *testing.T) {
	path := tempHome(t)
	token := strings.Repeat("t", 32)
	if err := saveConfig(path, config{Relay: "https://relay.example", Token: token}); err != nil {
		t.Fatal(err)
	}
	if err := setup([]string{"--machine", "https://other.example"}); err == nil {
		t.Fatal("moved to another relay and lost the token")
	}
	if err := setup([]string{"--machine", "https://relay.example"}); err != nil {
		t.Fatal(err)
	}
	if c, err := loadConfig(); err != nil || c.Token != token {
		t.Fatalf("%v %v", c, err)
	}
}

func TestAMachineHasNoToken(t *testing.T) {
	path := tempHome(t)
	if err := setup([]string{"--machine", "https://relay.example"}); err != nil {
		t.Fatal(err)
	}
	if b, _ := os.ReadFile(path); strings.Contains(string(b), "token") {
		t.Fatalf("%s", b)
	}
	if _, err := loadOwnerConfig(); err == nil {
		t.Fatal("a machine passed for the owner")
	}
}

func TestNamesStayOnThisSide(t *testing.T) {
	tempHome(t)
	status := http.StatusNoContent
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.Contains(r.URL.String(), "shop") {
			t.Errorf("the relay was told a name: %s", r.URL)
		}
		w.WriteHeader(status)
	}))
	defer s.Close()
	ctx, c := context.Background(), config{Relay: s.URL, Token: "t"}
	a, b := strings.Repeat("a", 64), strings.Repeat("b", 64)

	if err := enroll(ctx, c, "shop", a); err != nil {
		t.Fatal(err)
	}
	if err := enroll(ctx, c, "shop", a); err != nil {
		t.Fatalf("the same one again: %v", err)
	}
	if err := enroll(ctx, c, "shop", b); err == nil {
		t.Fatal("a name moved to another machine without a word")
	}
	if enroll(ctx, c, "Shop!", b) == nil || enroll(ctx, c, "shop2", "x") == nil {
		t.Fatal("a bad name or id was taken")
	}

	status = http.StatusInternalServerError
	if err := forget(ctx, c, "shop"); err == nil {
		t.Fatal("said it was forgotten")
	}
	if err := enroll(ctx, c, "shop2", b); err == nil {
		t.Fatal("said it was enrolled")
	}
	if all, _ := loadMachines(); len(all) != 1 || all["shop"].ID != a {
		t.Fatalf("%v", all)
	}
	status = http.StatusNoContent
	if err := forget(ctx, c, "shop"); err != nil {
		t.Fatal(err)
	}
	if all, _ := loadMachines(); len(all) != 0 {
		t.Fatalf("%v", all)
	}
}
