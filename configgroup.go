package main

// The group of several people on the page of  nlink config: the same as  nlink members, nlink pcs invite  and  nlink join.

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"maps"
	"net/http"
	"os"
	"slices"
	"strings"
)

// pageGroup is the group as the page shows it.
type pageGroup struct {
	Several bool         `json:"several"`
	NotIn   bool         `json:"notIn"` // the person is in one, but this computer is not
	Title   string       `json:"title"`
	Admin   bool         `json:"admin"` // also of oneself, without a group
	Me      string       `json:"me"`    // what one could be called
	Members []pageMember `json:"members"`
	Most    int          `json:"most"`  // members, or 0 if there is no limit
	Opens   []string     `json:"opens"` // the machines that the next invitation opens to all members
}

type pageMember struct {
	Name  string `json:"name"`
	Admin bool   `json:"admin"`
	You   bool   `json:"you"`
}

// groupNow does not ask the relay while a job may be changing the group.
func (p *page) groupNow(ctx context.Context, c config) (*pageGroup, error) {
	g, err := holdGroup(c)
	if err != nil {
		return nil, err
	}
	if p.roster.TryLock() {
		g, err = openGroup(ctx, c)
		p.roster.Unlock()
	} else if g.held.Root != "" {
		g.r, err = g.held.read()
	}
	if errors.Is(err, errNotInYet) {
		return &pageGroup{NotIn: true, Members: []pageMember{}, Opens: []string{}}, nil
	}
	if err != nil {
		return nil, err
	}
	shown := &pageGroup{Several: g.several(), Title: g.r.Title, Admin: g.mayManage() == nil, Me: ownName(), Most: g.most, Members: []pageMember{}, Opens: []string{}}
	self := g.self()
	for _, id := range g.inOrder() {
		m := g.r.Members[id]
		shown.Members = append(shown.Members, pageMember{Name: m.Name, Admin: m.Admin, You: id == self})
	}
	if shown.Admin {
		if shown.Opens, err = g.opens(ctx); err != nil {
			return nil, err
		}
	}
	return shown, nil
}

func (g *group) opens(ctx context.Context) ([]string, error) {
	mine, err := g.notYetTheGroups(ctx)
	return slices.AppendSeq([]string{}, slices.Values(slices.Sorted(maps.Keys(mine)))), err
}

// newPassphrase is what the page is asked for the passphrase of a key that is still to be made.
const newPassphrase = "New passphrase: "

func (p *page) ensureKey(j *pageJob) error {
	path, err := loginKeyPath()
	if err != nil {
		return err
	}
	if _, err := os.Stat(path); !errors.Is(err, os.ErrNotExist) {
		return err
	}
	pass, err := p.ask(j.ctx, newPassphrase)
	if err != nil {
		return err
	}
	return saveLoginKey(path, pass)
}

// changeGroup starts whatever changes the group.
func (p *page) changeGroup(w http.ResponseWriter, r *http.Request) {
	var in struct {
		Do, Name, Title, Me string
		Opens               []string // what the page said that it opens
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		refuse(w, "", err.Error())
		return
	}
	do, known := map[string]string{"invite": "", "pc": "", "leave": "", "promote": "promote", "demote": "demote", "forget": "remove-member"}[in.Do]
	c, err := loggedIn()
	if err == nil && !known {
		err = errors.New("there is no such change")
	}
	if err == nil && in.Do == "invite" {
		p.roster.Lock()
		err = mayInviteNow(r.Context(), c, in.Name, in.Me, in.Title, in.Opens)
		p.roster.Unlock()
	}
	if err != nil {
		code := ""
		if errors.Is(err, errOpensMore) {
			code = "opens"
		}
		refuse(w, code, err.Error())
		return
	}
	p.start(w, in.Do, "working", func(j *pageJob) error {
		if in.Do == "invite" || in.Do == "pc" {
			if err := p.ensureKey(j); err != nil {
				return err
			}
		}
		g, err := openGroup(j.ctx, c)
		if err != nil {
			return err
		}
		var note bytes.Buffer
		var l letIn
		name := in.Name
		switch in.Do {
		case "invite":
			l, err = g.letIn(j.ctx, name, in.Me, in.Title, &note)
		case "pc":
			l, err = g.letIn(j.ctx, "", ownName(), "", &note)
		case "leave":
			name = g.r.Title
			err = g.leave(j.ctx, &bytes.Buffer{})
		default:
			if err = g.change(j.ctx, do, name); err == nil {
				err = g.spread(&note)
			}
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		j.Name, j.Note, j.Commands = name, strings.TrimSpace(note.String()), l.Commands
		if l.Commands != "" {
			j.Until = l.Until.Local().Format("15:04")
		}
		return err
	})
}

var errOpensMore = errors.New("your machines have changed in the meantime")

func mayInviteNow(ctx context.Context, c config, name, me, title string, seen []string) error {
	g, err := openGroup(ctx, c)
	if err != nil {
		return err
	}
	if err := g.mayInvite(name, me, title); err != nil {
		return err
	}
	opens, err := g.opens(ctx)
	if err == nil && !slices.Equal(opens, seen) {
		err = errOpensMore
	}
	return err
}

type pageInvited struct {
	Title string `json:"title"`
	Name  string `json:"name"`
}

func (t *ticket) shown() *pageInvited {
	if t == nil {
		return nil
	}
	return &pageInvited{t.Title, t.Name}
}

// join takes the code of any invitation. One into a group of others is shown first; see accept.
func (p *page) join(w http.ResponseWriter, r *http.Request) {
	var in struct{ Code string }
	json.NewDecoder(r.Body).Decode(&in)
	c, err := loggedIn()
	var text []byte
	if err == nil {
		code := "" // the last word, if the whole command was pasted
		if parts := strings.Fields(in.Code); len(parts) > 0 {
			code = parts[len(parts)-1]
		}
		text, err = fetchText(r.Context(), c.Relay, code)
	}
	if err != nil {
		refuse(w, "", err.Error())
		return
	}
	t, ok := readTicket(text)
	if !ok {
		i, err := readInvitation(text)
		if err != nil {
			refuse(w, "", err.Error())
			return
		}
		p.start(w, "guest", "working", func(j *pageJob) error {
			name, note, err := acceptInvitation(j.ctx, i, "")
			p.mu.Lock()
			defer p.mu.Unlock()
			j.Name, j.Note, j.Until = name, note, shown(i.Until)
			return err
		})
		return
	}
	p.roster.Lock()
	_, err = mayJoin(r.Context(), c, t)
	p.roster.Unlock()
	if err != nil {
		refuse(w, "", err.Error())
		return
	}
	if t.Name == "" {
		p.startJoin(w, c, t)
		return
	}
	p.mu.Lock()
	p.invited = &t
	p.mu.Unlock()
	reply(w, struct{}{})
}

func (p *page) accept(w http.ResponseWriter, r *http.Request) {
	var in struct{ Yes bool }
	json.NewDecoder(r.Body).Decode(&in)
	c, err := loggedIn()
	if err != nil {
		refuse(w, "", err.Error())
		return
	}
	p.mu.Lock()
	t := p.invited
	p.invited = nil
	p.mu.Unlock()
	if t == nil || !in.Yes {
		reply(w, struct{}{})
		return
	}
	p.startJoin(w, c, *t)
}

func (p *page) startJoin(w http.ResponseWriter, c config, t ticket) {
	p.start(w, "join", "working", func(j *pageJob) error {
		if err := p.ensureKey(j); err != nil {
			return err
		}
		g, err := mayJoin(j.ctx, c, t)
		if err == nil {
			err = g.join(j.ctx, t)
		}
		p.mu.Lock()
		defer p.mu.Unlock()
		j.Name = t.Title
		return err
	})
}
