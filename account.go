package main

// What the account holds, after a login: its machines and its computers.

import (
	"cmp"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
	"time"
)

type listed struct {
	ID    string `json:"id"`
	Name  string `json:"name"`
	Added int64  `json:"added"` // computers only, in milliseconds
}

func loggedIn() (config, error) {
	c, err := loadOwnerConfig()
	if err == nil && c.Group == "" {
		err = errors.New("this is for a login: run  nlink login")
	}
	return c, err
}

// known is a machine as this computer sees it.
type known struct {
	Name    string `json:"name"`    // what this computer calls it
	Account string `json:"account"` // what the account calls it, or ""
	Enter   bool   `json:"enter"`   // whether this computer has what it takes to log in there
	Guest   string `json:"guest"`   // until when, if it is somebody else's
}

func (k known) String() string {
	switch {
	case k.Guest != "":
		return k.Name + "  (you are a guest, until " + k.Guest + ")"
	case k.Account == "":
		return k.Name + "  (not in your account)"
	case !k.Enter:
		return k.Name + "  (not from this computer: add it on its network first)"
	case k.Name != k.Account:
		return k.Name + "  (in your account: " + k.Account + ")"
	}
	return k.Name
}

// knownMachines are the account's, by the names this computer knows them by, and what else this computer has.
func knownMachines(ctx context.Context, c config) ([]known, error) {
	var machines []listed
	if c.Group != "" {
		if err := c.call(ctx, http.MethodGet, "/machines", nil, &machines); err != nil {
			return nil, err
		}
	}
	here, err := loadMachines()
	if err != nil {
		return nil, err
	}
	names := slices.Sorted(maps.Keys(here))
	all := []known{}
	inAccount := map[string]bool{}
	for _, m := range machines {
		inAccount[m.ID] = true
		i := slices.IndexFunc(names, func(n string) bool { return here[n].ID == m.ID && here[n].HostKey != "" && here[n].Guest == nil })
		if i < 0 {
			all = append(all, known{Name: m.Name, Account: m.Name})
		} else {
			all = append(all, known{Name: names[i], Account: m.Name, Enter: true})
		}
	}
	for _, n := range names {
		if g := here[n].Guest; g != nil {
			all = append(all, known{Name: n, Enter: true, Guest: shown(g.Until)})
		} else if !inAccount[here[n].ID] {
			all = append(all, known{Name: n, Enter: here[n].HostKey != ""})
		}
	}
	slices.SortFunc(all, func(a, b known) int { return strings.Compare(a.String(), b.String()) })
	return all, nil
}

func listAccount(ctx context.Context, c config, out io.Writer) error {
	_, groupErr := openGroup(ctx, c)
	if groupErr != nil && !errors.Is(groupErr, errNotInYet) {
		return groupErr
	}
	all, err := knownMachines(ctx, c)
	for _, m := range all {
		fmt.Fprintln(out, m)
	}
	return cmp.Or(err, groupErr)
}

func listPCs(ctx context.Context, c config) ([]listed, string, error) {
	key, err := ensurePCKey()
	if err != nil {
		return nil, "", err
	}
	var all []listed
	err = c.call(ctx, http.MethodGet, "/pcs", nil, &all)
	slices.SortFunc(all, func(a, b listed) int { return strings.Compare(a.Name+a.ID, b.Name+b.ID) })
	return all, machineID(key), err
}

func short(id string) string { return id[:min(8, len(id))] }

func pcs(ctx context.Context, c config, out io.Writer) error {
	all, self, err := listPCs(ctx, c)
	if err != nil {
		return err
	}
	g, err := openGroup(ctx, c)
	if err != nil && !errors.Is(err, errNotInYet) {
		return err
	}
	for _, p := range all {
		mark := ""
		if p.ID == self {
			mark = "  (this one)"
		} else if g.several() && !g.hasPC(p.ID) {
			mark = "  (not in the group: nlink pcs invite)"
		}
		fmt.Fprintf(out, "%-20s %s  added %s%v\n", p.Name, short(p.ID), time.UnixMilli(p.Added).Format("2006-01-02"), mark)
	}
	return nil
}

// forgetPC takes a computer out of the account, by its name or the start of its id.
func forgetPC(ctx context.Context, c config, which string, out io.Writer) error {
	all, self, err := listPCs(ctx, c)
	if err != nil {
		return err
	}
	var found []listed
	for _, p := range all {
		if p.Name == which || (len(which) >= 8 && strings.HasPrefix(p.ID, which)) {
			found = append(found, p)
		}
	}
	switch {
	case len(found) == 0:
		return fmt.Errorf("no computer is called %s: see  nlink pcs", which)
	case len(found) > 1:
		return fmt.Errorf("more than one computer is called %s: give the id that  nlink pcs  shows", which)
	case found[0].ID == self:
		return errors.New("that is this computer: use  nlink logout")
	}
	g, err := openGroup(ctx, c)
	if err != nil {
		return err
	}
	done, err := g.forgetPC(ctx, found[0].ID, stderr)
	if err == nil && !done {
		err = c.call(ctx, http.MethodDelete, "/pc?pc="+found[0].ID, nil, nil)
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(out, "%s is out of your account, and its connections are cut\n", found[0].Name)
	return nil
}

type monthsUse struct {
	Used  int64  `json:"used"`
	Limit *int64 `json:"limit"` // null: this relay has none
}

// showUsage says how much of the month's allowance is gone. The relay counts in months of UTC.
func showUsage(ctx context.Context, c config, now time.Time, out io.Writer) error {
	var u monthsUse
	if err := c.call(ctx, http.MethodGet, "/usage", nil, &u); err != nil {
		return err
	}
	if u.Limit == nil {
		fmt.Fprintf(out, "%s through the relay this month\n", size(u.Used))
		return nil
	}
	now = now.UTC()
	next := time.Date(now.Year(), now.Month()+1, 1, 0, 0, 0, 0, time.UTC)
	fmt.Fprintf(out, "%s of %s through the relay this month; it starts anew at %s\n", size(u.Used), size(*u.Limit), shown(next))
	if u.Used > *u.Limit {
		fmt.Fprintln(out, "That is all of it: until then, a connection through the relay ends after about 20 MB")
	}
	fmt.Fprintln(out, "What connects directly does not count")
	return nil
}

func size(bytes int64) string {
	if bytes < 1e9 {
		return fmt.Sprintf("%.1f MB", float64(bytes)/1e6)
	}
	return fmt.Sprintf("%.1f GB", float64(bytes)/1e9)
}

// deleteAccount asks twice: at the terminal, and with a new login.
func deleteAccount(ctx context.Context, c config, in io.Reader, open func(string) error, say io.Writer) error {
	fmt.Fprint(say, "This deletes your account: no computer of yours can log in to your machines through the relay after it.\n"+
		"Type  delete  to go on: ")
	answer, err := io.ReadAll(io.LimitReader(lineReader{in}, 64))
	if err != nil {
		return err
	}
	if strings.TrimSpace(string(answer)) != "delete" {
		return errors.New("nothing was deleted")
	}
	err = askBrowser(ctx, c.Relay, "delete", "", open, say, func(ctx context.Context, idToken string) error {
		body, _ := json.Marshal(map[string]string{"idToken": idToken})
		if err := c.call(ctx, http.MethodDelete, "/account", body, nil); err != nil {
			return err
		}
		return dropLogin(c)
	})
	if err == nil {
		fmt.Fprintln(say, "Your account is deleted.")
	}
	return err
}

func pcsCommand(ctx context.Context, args []string) error {
	forget := len(args) == 2 && args[0] == "forget"
	invite := len(args) == 1 && args[0] == "invite"
	if len(args) != 0 && !forget && !invite {
		return errors.New(usage)
	}
	c, err := loggedIn()
	if err != nil {
		return err
	}
	if invite {
		g, err := openGroup(ctx, c)
		if err != nil {
			return err
		}
		return g.invitePC(ctx, os.Stdout, stderr)
	}
	if forget {
		return forgetPC(ctx, c, args[1], stdout)
	}
	return pcs(ctx, c, stdout)
}
