package main

// A group of several people, where they sit. Each has an account of their own and signs with it; what they share is the
// roster (roster.go), which begins with the first invitation.
//
// The relay hands the roster out, but could keep quiet about a change. So whoever makes one also takes it to the
// machines, over ssh, and is told which of them do not have it yet.

import (
	"bytes"
	"cmp"
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"maps"
	"net/http"
	"net/url"
	"os"
	"os/user"
	"slices"
	"strings"
	"time"
)

// group is this computer's hold on the roster. Without a group of several, r is empty.
type group struct {
	c    config
	key  ed25519.PrivateKey
	held heldRoster
	r    *roster
	path string
	most int // people that the relay lets into a group, or 0 for any number
}

var (
	errNotInYet  = errors.New("this computer is not in your group yet. On one that is, run  nlink pcs invite , and here what it prints")
	errOnlyAdmin = errors.New("only an administrator may do that")
)

func holdGroup(c config) (*group, error) {
	g := &group{c: c, r: &roster{}}
	var err error
	if g.key = c.key; g.key == nil {
		if g.key, err = ensurePCKey(); err != nil {
			return nil, err
		}
	}
	if g.path, err = rosterPath(); err != nil {
		return nil, err
	}
	g.held, err = loadHeld(g.path)
	return g, err
}

// openGroup is the group as it is now. It returns errNotInYet with it if this person has one, but not this computer.
func openGroup(ctx context.Context, c config) (*group, error) {
	g, err := holdGroup(c)
	if err != nil {
		return nil, err
	}
	return g, g.sync(ctx)
}

func (g *group) sync(ctx context.Context) error {
	res, b, err := g.c.send(ctx, http.MethodGet, fmt.Sprintf("/roster?from=%d", len(g.held.Entries)), nil)
	if err != nil {
		return err
	}
	var now groupEntries
	switch {
	case res.StatusCode == http.StatusUnauthorized:
		return errUnknownComputer
	case res.StatusCode != http.StatusOK && g.held.Root == "": // a relay from before there were groups
	case res.StatusCode != http.StatusOK:
		return fmt.Errorf("relay: %w (%s)", errors.New(strings.TrimSpace(string(b))), res.Status)
	case json.Unmarshal(b, &now) != nil:
		return errors.New("relay: unexpected reply")
	}
	g.most = now.Most
	if g.held.Root != "" {
		if g.r, err = g.held.read(); err != nil {
			return err
		}
		if g.r.Group != now.Group {
			if err := g.drop(); err != nil {
				return err
			}
		}
	}
	if g.held.Root == "" {
		if now.Group != "" {
			return errNotInYet
		}
		return nil
	}
	if g.r, err = g.held.take(now.Entries); err != nil {
		return err
	}
	if len(now.Entries) == 0 {
		return nil
	}
	return errors.Join(g.held.save(g.path), g.adopt())
}

// drop forgets a group that this person is not in any more, and the machines that came with it.
func (g *group) drop() error {
	g.held, g.r = heldRoster{}, &roster{}
	if err := os.Remove(g.path); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	return g.adopt()
}

// adopt makes this computer's list of machines agree with the group's.
func (g *group) adopt() error {
	here, err := loadMachines()
	if err != nil {
		return err
	}
	ids := map[string]bool{}
	for name, m := range here {
		if _, ours := g.r.Machines[m.ID]; m.Group && !ours {
			delete(here, name)
		} else if m.Guest == nil && m.HostKey != "" {
			ids[m.ID] = true
		}
	}
	for id, m := range g.r.Machines {
		if ids[id] {
			continue
		}
		name := m.Name
		for i := 2; ; i++ { // two people may have called two machines the same
			if old, taken := here[name]; (!taken || old.ID == id && old.Guest == nil) && checkName(name) == nil {
				break
			}
			name = fmt.Sprintf("%s-%d", m.Name, i)
		}
		here[name] = machine{ID: id, User: m.User, HostKey: m.Host, Group: true}
	}
	return saveMachines(here)
}

func (g *group) several() bool { return g.r.N > 0 }

func (g *group) self() string { return g.r.personOf(hexPublic(g.key)) }

// mayManage is for what only administrators do. Someone who is in no group is their own.
func (g *group) mayManage() error {
	if g.several() && !g.r.Members[g.self()].Admin {
		return errOnlyAdmin
	}
	return nil
}

var errTooSlow = errors.New("somebody else changed the group at the same time; try again")

// put has the next entry of the group's roster taken, signed with key.
func (g *group) put(ctx context.Context, key ed25519.PrivateKey, e rosterEntry) error {
	id := cmp.Or(g.r.Group, e.Group)
	for range 5 {
		s := g.r.next(key, time.Now().UnixMilli(), e)
		probe, err := g.held.read()
		if err != nil {
			return err
		}
		if err := probe.add(s); err != nil { // the relay would refuse it too
			return err
		}
		b, _ := json.Marshal(s)
		res, answer, err := g.c.send(ctx, http.MethodPost, "/roster?"+url.Values{"group": {id}}.Encode(), b)
		if err != nil {
			return err
		}
		why := strings.TrimSpace(string(answer))
		switch {
		case res.StatusCode == http.StatusOK:
			g.held.Root = cmp.Or(g.held.Root, hashOf(s.Body))
			if g.r, err = g.held.take([]signedEntry{s}); err != nil {
				return err
			}
			return g.held.save(g.path)
		case res.StatusCode != http.StatusConflict || why != "does not follow the last entry":
			return fmt.Errorf("relay: %w (%s)", errors.New(why), res.Status)
		case e.Do == "found" || e.Do == "add-member":
			return errTooSlow
		}
		if err := g.sync(ctx); err != nil {
			return err
		}
	}
	return errTooSlow
}

// loginLine is this computer's ssh key without its comment.
func loginLine() (string, error) {
	pub, err := ensureLoginKey()
	if err != nil {
		return "", err
	}
	k, err := plainKey(pub)
	if err != nil {
		return "", err
	}
	return sshLine(k), nil
}

// ownName is what others call this person, if they do not say.
func ownName() string {
	if u, err := user.Current(); err == nil {
		name := strings.ToLower(u.Username[strings.LastIndexByte(u.Username, '\\')+1:])
		if validName.MatchString(name) {
			return name
		}
	}
	return pcName()
}

// begin gives the person a roster, with the machines that this computer knows.
func (g *group) begin(ctx context.Context, me, title string) error {
	if !g.several() {
		login, err := loginLine()
		if err != nil {
			return err
		}
		random := make([]byte, 16)
		rand.Read(random)
		err = g.put(ctx, g.key, rosterEntry{Do: "found", Group: "g" + hex.EncodeToString(random), Title: cmp.Or(title, me), Member: g.c.Group,
			Name: me, PC: hexPublic(g.key), PCName: pcName(), Login: login})
		if err != nil {
			return err
		}
	} else if title != "" && title != g.r.Title {
		if err := g.put(ctx, g.key, rosterEntry{Do: "set-title", Title: title}); err != nil {
			return err
		}
	}
	mine, err := g.notYetTheGroups(ctx)
	if err != nil {
		return err
	}
	for _, name := range slices.Sorted(maps.Keys(mine)) {
		if err := g.putMachine(ctx, name, mine[name]); err != nil {
			return err
		}
	}
	return nil
}

func (g *group) putMachine(ctx context.Context, name string, m machine) error {
	return g.put(ctx, g.key, rosterEntry{Do: "add-machine", Machine: m.ID, Name: name, Host: m.HostKey, User: m.User})
}

// notYetTheGroups are the machines of the account that this computer can log in to and the roster does not have.
func (g *group) notYetTheGroups(ctx context.Context) (map[string]machine, error) {
	var account []listed
	if err := g.c.call(ctx, http.MethodGet, "/machines", nil, &account); err != nil {
		return nil, err
	}
	here, err := loadMachines()
	if err != nil {
		return nil, err
	}
	maps.DeleteFunc(here, func(_ string, m machine) bool {
		_, there := g.r.Machines[m.ID]
		return there || m.Guest != nil || m.HostKey == "" || !slices.ContainsFunc(account, func(l listed) bool { return l.ID == m.ID })
	})
	return here, nil
}

// spread takes the roster to every machine, and says which do not have it yet.
func (g *group) spread(say io.Writer) error {
	here, err := loadMachines()
	if err != nil {
		return err
	}
	type result struct {
		name string
		err  error
	}
	results := make(chan result)
	unlock() // once, and not for each
	turns := make(chan bool, 16)
	if asksEachTime() {
		turns = make(chan bool, 1)
	}
	asked := 0
	for name, m := range here {
		if _, ours := g.r.Machines[m.ID]; !ours || m.Guest != nil {
			continue
		}
		asked++
		go func() {
			turns <- true
			err := g.held.bring(name, m)
			if errors.Is(err, errOlderThere) {
				if _, err = updateMachine(context.Background(), name, m, ""); err == nil {
					err = g.held.bring(name, m)
				} else {
					err = fmt.Errorf("its nlink was too old for a group, and could not be updated: %w", err)
				}
			}
			<-turns
			results <- result{name, err}
		}()
	}
	var not []result
	for range asked {
		if r := <-results; r.err != nil {
			not = append(not, r)
		}
	}
	slices.SortFunc(not, func(a, b result) int { return strings.Compare(a.name, b.name) })
	for _, r := range not {
		fmt.Fprintf(say, "%s does not know of this yet: %v\n", r.name, r.err)
	}
	if len(not) > 0 {
		fmt.Fprintln(say, "A machine that is off or closed learns of it when it is back.")
	}
	return nil
}

func (g *group) byName(name string) (string, error) {
	var ids []string
	for id, m := range g.r.Members {
		if m.Name == name {
			ids = append(ids, id)
		}
	}
	if len(ids) == 0 {
		return "", fmt.Errorf("no member is called %s: see  nlink members", name)
	}
	return ids[0], nil
}

// ticket is what the code of an invitation into a group stands for.
type ticket struct {
	Group  string  `json:"group"`
	Title  string  `json:"title"`
	Root   string  `json:"root"`
	Name   string  `json:"member"` // what the new member is called; "" if it is for one more computer
	Once   []byte  `json:"seed"`   // of the key that the permit is for
	Permit *permit `json:"permit"`
}

func readTicket(text []byte) (t ticket, ok bool) {
	err := json.Unmarshal(text, &t)
	return t, err == nil && len(t.Once) == ed25519.SeedSize && t.Permit != nil && validGroup.MatchString(t.Group) && hexKey.MatchString(t.Root) &&
		groupTitle.MatchString(t.Title) && (t.Name == "" || validName.MatchString(t.Name)) && (t.Name == "") == (t.Permit.Member != "")
}

// letIn is what the other side runs to accept an invitation into a group.
type letIn struct {
	Commands string
	Until    time.Time
}

// issue leaves a ticket at the relay: for a new member of that name, or with "" for one more computer of one's own.
func (g *group) issue(ctx context.Context, name string) (letIn, error) {
	seed := make([]byte, ed25519.SeedSize)
	rand.Read(seed)
	member := ""
	if name == "" {
		member = g.self()
	}
	until := time.Now().Add(redeemWithin).Round(time.Second)
	t := ticket{Group: g.r.Group, Title: g.r.Title, Root: g.r.Root, Name: name, Once: seed,
		Permit: g.r.newPermit(g.key, member, hexPublic(ed25519.NewKeyFromSeed(seed)), until.UnixMilli())}
	code := newCode()
	if err := g.c.leave(ctx, code, t, until); err != nil {
		return letIn{}, err
	}
	at := ""
	if g.c.Relay != hostedRelay {
		at = " " + g.c.Relay
	}
	return letIn{fmt.Sprintf("nlink login%s\nnlink join %s", at, code), until}, nil
}

func yes(in io.Reader) bool {
	b, err := io.ReadAll(io.LimitReader(lineReader{in}, 16))
	return err == nil && slices.Contains([]string{"y", "yes"}, strings.ToLower(strings.TrimSpace(string(b))))
}

var errNothingDone = errors.New("nothing was changed")

// mayJoin tells whether this computer can accept the invitation. The group it returns is still the one before.
func mayJoin(ctx context.Context, c config, t ticket) (*group, error) {
	g, err := holdGroup(c)
	if err != nil {
		return nil, err
	}
	if err := g.sync(ctx); err != nil && !errors.Is(err, errNotInYet) {
		return nil, err
	}
	switch {
	case g.several() && g.r.Group == t.Group:
		return nil, errors.New("this computer is in that group already")
	case g.several():
		return nil, errors.New("you are in a group already: leave it first, with  nlink members leave")
	case t.Permit.Member != "" && t.Permit.Member != c.Group:
		return nil, errors.New("this is for another computer of whoever made it. For another person:  nlink members invite NAME")
	}
	return g, nil
}

func joinGroup(ctx context.Context, c config, t ticket, sure bool, in io.Reader, say io.Writer) error {
	g, err := mayJoin(ctx, c, t)
	if err != nil {
		return err
	}
	if t.Name != "" && !sure {
		fmt.Fprintf(say, "You are invited into the group %s, as %s. Its administrators can take you out again. Join? [y/N] ", t.Title, t.Name)
		if !yes(in) {
			return errNothingDone
		}
	}
	if err := g.join(ctx, t); err != nil {
		return err
	}
	fmt.Fprintf(say, "You are in the group %s. Its machines:\n\n", g.r.Title)
	for _, m := range slices.SortedFunc(maps.Values(g.r.Machines), func(a, b rosterMachine) int { return strings.Compare(a.Name, b.Name) }) {
		fmt.Fprintf(say, "  nlink %s\n", m.Name)
	}
	return nil
}

// join accepts an invitation into a group, for a person or for one more of their computers.
func (g *group) join(ctx context.Context, t ticket) error {
	c := g.c
	login, err := loginLine()
	if err != nil {
		return err
	}
	once := ed25519.NewKeyFromSeed(t.Once)
	b, _ := json.Marshal(t.Permit)
	for tries := 0; ; tries++ {
		var now groupEntries
		if err := (config{Relay: c.Relay, Group: t.Group, key: once}).call(ctx, http.MethodPost, "/roster?permit=1", b, &now); err != nil {
			return err
		}
		g.held = heldRoster{Root: t.Root}
		if g.r, err = g.held.take(now.Entries); err != nil {
			return err
		}
		e := rosterEntry{Do: "add-pc", Member: c.Group, PC: hexPublic(g.key), PCName: pcName(), Login: login, Permit: t.Permit}
		if t.Name != "" {
			e.Do, e.Name = "add-member", t.Name
		}
		if err = g.put(ctx, once, e); err == nil {
			break
		}
		if !errors.Is(err, errTooSlow) || tries == 5 {
			return err
		}
	}
	return g.adopt()
}

var errMembersUsage = errors.New(`usage: nlink members
       nlink members invite NAME [--group TITLE] [--as YOUR-NAME] [--yes]
       nlink members promote NAME | demote NAME | forget NAME
       nlink members leave`)

func membersCommand(ctx context.Context, args []string, in io.Reader, out, say io.Writer) error {
	c, err := loggedIn()
	if err != nil {
		return err
	}
	g, err := openGroup(ctx, c)
	if err != nil {
		return err
	}
	switch {
	case len(args) == 0:
		return g.show(out)
	case args[0] == "invite" && len(args) > 1:
		return g.inviteMember(ctx, args[1], args[2:], in, out, say)
	case args[0] == "leave" && len(args) == 1:
		return g.leave(ctx, say)
	case len(args) != 2:
		return errMembersUsage
	}
	do, ok := map[string]string{"promote": "promote", "demote": "demote", "forget": "remove-member"}[args[0]]
	if !ok {
		return errMembersUsage
	}
	if err := g.change(ctx, do, args[1]); err != nil {
		return err
	}
	return g.changed(args[1], do, say)
}

// change promotes, demotes or removes a member. The machines are still to be told.
func (g *group) change(ctx context.Context, do, name string) error {
	if !g.several() {
		return errors.New("you are in no group: it begins with  nlink members invite NAME")
	}
	if err := g.mayManage(); err != nil {
		return err
	}
	who, err := g.byName(name)
	if err != nil {
		return err
	}
	if who == g.self() && do == "remove-member" {
		return errors.New("that is you: use  nlink members leave")
	}
	return g.put(ctx, g.key, rosterEntry{Do: do, Member: who})
}

func (g *group) changed(name, do string, say io.Writer) error {
	switch do {
	case "promote":
		fmt.Fprintf(say, "%s is an administrator now\n", name)
	case "demote":
		fmt.Fprintf(say, "%s is no administrator any more\n", name)
	default:
		fmt.Fprintf(say, "%s is out of the group, and their connections are cut.\n"+
			"What they left on the machines themselves is still there: programs, and keys for the machine's own ssh.\n", name)
	}
	return g.spread(say)
}

// inOrder are the ids of the members by their names.
func (g *group) inOrder() []string {
	return slices.SortedFunc(maps.Keys(g.r.Members), func(a, b string) int {
		return cmp.Or(strings.Compare(g.r.Members[a].Name, g.r.Members[b].Name), strings.Compare(a, b))
	})
}

func (g *group) show(out io.Writer) error {
	if !g.several() {
		fmt.Fprintln(out, "You are in no group. To let others in to all your machines:  nlink members invite NAME")
		return nil
	}
	fmt.Fprintf(out, "%s\n", g.r.Title)
	self := g.self()
	for _, id := range g.inOrder() {
		m := g.r.Members[id]
		line := "  %-20s member"
		if m.Admin {
			line = "  %-20s administrator"
		}
		if id == self {
			line += "  (you)"
		}
		fmt.Fprintf(out, line+"\n", m.Name)
	}
	if g.r.admins() == 1 && len(g.r.Members) > 1 {
		fmt.Fprintln(out, "There is one administrator. If they lose their computer, nobody can change the group:  nlink members promote NAME")
	}
	return nil
}

func (g *group) inviteMember(ctx context.Context, name string, args []string, in io.Reader, out, say io.Writer) error {
	fs := newFlags("members invite")
	title := fs.String("group", "", "what your group is called, such as your company")
	me := fs.String("as", ownName(), "what the others will call you, if the group is new")
	sure := fs.Bool("yes", false, "do not ask")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if fs.NArg() > 0 {
		return errMembersUsage
	}
	if err := g.mayInvite(name, *me, *title); err != nil {
		return err
	}
	mine, err := g.notYetTheGroups(ctx)
	if err != nil {
		return err
	}
	if len(mine) > 0 && !*sure {
		fmt.Fprintf(say, "All members of the group can log in to all of these:\n\n%s\n", "  "+strings.Join(slices.Sorted(maps.Keys(mine)), "\n  "))
		fmt.Fprint(say, "\nIf some of them are not for the others, use another account for the group. Go on? [y/N] ")
		if !yes(in) {
			return errNothingDone
		}
	}
	l, err := g.letIn(ctx, name, *me, *title, say)
	if err != nil {
		return err
	}
	fmt.Fprintf(say, "Send this to %s, who installs nlink and runs it before %s:\n\n", name, l.Until.Local().Format("15:04"))
	fmt.Fprintln(out, l.Commands)
	return nil
}

func (g *group) full() bool { return g.most > 0 && len(g.r.Members) >= g.most }

func (g *group) mayInvite(name, me, title string) error {
	switch {
	case !validName.MatchString(name):
		return badName(name)
	case !validName.MatchString(me):
		return badName(me)
	case title != "" && !groupTitle.MatchString(title):
		return errors.New(`the group's name can have up to 60 letters, and none of  < > & " \`)
	}
	if err := g.mayManage(); err != nil {
		return err
	}
	if _, err := g.byName(name); err == nil || !g.several() && name == me {
		return fmt.Errorf("a member is called %s already: choose another name", name)
	}
	if g.full() {
		return fmt.Errorf("the group is full: it can have up to %d members", g.most)
	}
	return nil
}

// letIn makes an invitation for a new member of that name, or with "" for one more computer of one's own. It need not
// go to each machine's network.
func (g *group) letIn(ctx context.Context, name, me, title string, say io.Writer) (letIn, error) {
	if err := g.begin(ctx, me, title); err != nil {
		return letIn{}, err
	}
	if err := g.spread(say); err != nil {
		return letIn{}, err
	}
	return g.issue(ctx, name)
}

// leave takes this person out of the group. The machines learn of it from the relay: we may not log in there any more.
func (g *group) leave(ctx context.Context, say io.Writer) error {
	if !g.several() {
		return errors.New("you are in no group")
	}
	if len(g.r.Members) == 1 {
		return errors.New("you are the only one in the group")
	}
	title := g.r.Title
	if err := g.put(ctx, g.key, rosterEntry{Do: "remove-member", Member: g.self()}); err != nil {
		return err
	}
	if err := g.drop(); err != nil {
		return err
	}
	fmt.Fprintf(say, "You are out of the group %s\n", title)
	return nil
}

// logOut takes this computer out of the roster, so that no machine lets it in. Without a group there is nothing to do.
func (g *group) logOut(ctx context.Context) error {
	if !g.several() {
		return nil
	}
	self := g.self()
	err := error(nil)
	if m := g.r.Members[self]; len(g.r.Members) == 1 && len(m.PCs) == 1 {
		// Nobody could sign for the group after this. The machines are the person's own again.
		err = g.c.call(ctx, http.MethodDelete, "/roster", nil, nil)
	} else {
		err = g.put(ctx, g.key, rosterEntry{Do: "remove-pc", Member: self, PC: hexPublic(g.key)})
	}
	if err != nil {
		return err
	}
	return g.drop()
}

func (g *group) invitePC(ctx context.Context, out, say io.Writer) error {
	l, err := g.letIn(ctx, "", ownName(), "", say)
	if err != nil {
		return err
	}
	fmt.Fprintf(say, "On the other computer, install nlink and run these before %s:\n\n", l.Until.Local().Format("15:04"))
	fmt.Fprintln(out, l.Commands)
	return nil
}

// pcID is what the relay calls the computer with this key.
func pcID(key string) string {
	b, _ := hex.DecodeString(key)
	return idOf(b)
}

// forgetPC takes one of this person's computers out, if the roster has it. id is as the relay has it.
func (g *group) forgetPC(ctx context.Context, id string, say io.Writer) (bool, error) {
	self := g.self()
	for key := range g.r.Members[self].PCs {
		if pcID(key) != id {
			continue
		}
		if err := g.put(ctx, g.key, rosterEntry{Do: "remove-pc", Member: self, PC: key}); err != nil {
			return true, err
		}
		return true, g.spread(say)
	}
	return false, nil
}

func (g *group) hasPC(id string) bool {
	for key := range g.r.Members[g.self()].PCs {
		if pcID(key) == id {
			return true
		}
	}
	return false
}

// sendRoster gives a machine that is being added the roster it is to go by from now on.
func (g *group) sendRoster(ctx context.Context, name string, m machine, in io.Writer) error {
	if !g.several() {
		return nil
	}
	if _, there := g.r.Machines[m.ID]; !there {
		if err := g.putMachine(ctx, name, m); err != nil {
			return err
		}
	}
	b, err := json.Marshal(g.held)
	if err != nil {
		return err
	}
	_, err = in.Write(append(append([]byte(rosterLine), b...), '\n'))
	return err
}

// rosterLine begins the line of add that has the roster.
const rosterLine = "roster "

func readRosterLine(line []byte) (heldRoster, bool, error) {
	var h heldRoster
	text, ok := bytes.CutPrefix(line, []byte(rosterLine))
	if !ok {
		return h, false, nil
	}
	return h, true, json.Unmarshal(text, &h)
}
