package main

// nlink config: a page in the browser of this computer, to log in and to add machines.
// It is served on 127.0.0.1 only, to the one browser it was opened in, and it ends when that page is closed.
// It calls the same functions as the commands. No private key and nothing typed there leaves this program except
// to ssh.

import (
	"cmp"
	"context"
	"crypto/rand"
	"crypto/subtle"
	"embed"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"os"
	"os/exec"
	"regexp"
	"runtime"
	"strconv"
	"strings"
	"sync"
	"time"
)

//go:embed configpage
var pageFiles embed.FS

const (
	pageUnopened = 5 * time.Minute // how long the page may take to be opened
	pageUnseen   = 3 * time.Minute // browsers let a page in the background speak about once a minute
)

type page struct {
	ctx    context.Context
	origin string // http://127.0.0.1:PORT
	once   string // in the address that is opened; good for one browser
	key    string // what that browser got for it
	askKey string // for the program that ssh starts to ask

	mu         sync.Mutex
	opened     bool
	seen       time.Time
	loginStop  context.CancelFunc // while a login is awaited
	loginError string
	job        *pageJob // the last one, or the one going on
	jobs       int
	questions  int
	invited    *ticket // into a group, until it is accepted or not
	newer      *newRelease
	updated    string // the release that was installed since this one started

	asking sync.Mutex // held while a question is on the page
	roster sync.Mutex // held by whoever may change what this computer holds of its group
}

// pageJob is something that takes a while and may ask: adding a machine, or a change to the group. What is exported is shown on the page; page.mu guards it.
type pageJob struct {
	ID       int       `json:"id"`
	Do       string    `json:"do"`
	Step     string    `json:"step"`
	Question *question `json:"question,omitempty"`
	Done     bool      `json:"done"`
	Name     string    `json:"name,omitempty"`
	Commands string    `json:"commands,omitempty"` // for the one who was invited
	Lines    []addLine `json:"lines,omitempty"`    // to run on the machine to add, while that is waited for
	Until    string    `json:"until,omitempty"`
	Machines bool      `json:"machines,omitempty"` // there are some to update as well
	Said     []string  `json:"said,omitempty"`     // how it went with each of them
	Note     string    `json:"note,omitempty"`
	Error    string    `json:"error,omitempty"`

	ctx   context.Context
	stop  context.CancelFunc
	asked map[string]bool
}

// in is the job in the language of the page's reader.
func (j *pageJob) in(w http.ResponseWriter) *pageJob {
	if j == nil {
		return nil
	}
	said := *j
	said.Note, said.Error = words(w, j.Note), words(w, j.Error)
	said.Said = nil
	for _, line := range j.Said {
		said.Said = append(said.Said, words(w, line))
	}
	return &said
}

type question struct {
	ID          int    `json:"id"`
	Kind        string `json:"kind"` // "host" for yes or no, "secret" for anything typed, "choose" for a new passphrase
	Text        string `json:"text"`
	Fingerprint string `json:"fingerprint,omitempty"`
	Again       bool   `json:"again"` // the last answer was not taken
	answer      chan string
}

func randomKey() string {
	b := make([]byte, 16)
	rand.Read(b) // never fails
	return hex.EncodeToString(b)
}

func configPage(ctx context.Context, open func(string) error, say io.Writer) error {
	if runtime.GOOS == "linux" && os.Getenv("DISPLAY") == "" && os.Getenv("WAYLAND_DISPLAY") == "" {
		return errors.New("this computer has no screen to open a browser on; use  nlink login  and  nlink add")
	}
	listener, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return err
	}
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	p := newPage(ctx, "http://"+listener.Addr().String())
	self, err := os.Executable()
	if err != nil {
		return err
	}
	sshEnv = p.askEnv(self)
	ask = func(prompt string) (string, error) { return p.ask(ctx, prompt) }

	if !ownRelay() {
		go func() { // once: without an answer the page says nothing
			r, _ := lookForRelease(ctx)
			p.mu.Lock()
			p.newer = r
			p.mu.Unlock()
		}()
	}

	server := &http.Server{Handler: p, ReadHeaderTimeout: 10 * time.Second}
	go server.Serve(listener)
	defer server.Close()
	address := p.origin + "/#" + p.once
	fmt.Fprintf(say, "The page is open in the browser of this computer:\n\n  %s\n\n"+
		"It ends when you close the page, or with Ctrl-C.\n", address)
	if err := open(address); err != nil {
		fmt.Fprintf(say, "(could not open a browser: %v)\n", err)
	}
	p.waitUntilClosed(ctx, 5*time.Second)
	return nil
}

func newPage(ctx context.Context, origin string) *page {
	return &page{ctx: ctx, origin: origin, once: randomKey(), key: randomKey(), askKey: randomKey(), seen: time.Now()}
}

// waitUntilClosed returns when nothing has been heard from the page for a while and nothing is going on.
func (p *page) waitUntilClosed(ctx context.Context, every time.Duration) {
	tick := time.NewTicker(every)
	defer tick.Stop()
	last := time.Now().Round(0) // the wall clock, which goes on while the computer sleeps
	for {
		select {
		case <-ctx.Done():
			return
		case <-tick.C:
		}
		now := time.Now().Round(0)
		p.mu.Lock()
		if now.Sub(last) > every+30*time.Second { // it slept: the page has not had its turn yet
			p.seen = time.Now()
		}
		last = now
		patience := pageUnseen
		if !p.opened {
			patience = pageUnopened
		}
		over := time.Since(p.seen) > patience && p.loginStop == nil && !p.working()
		p.mu.Unlock()
		if over {
			return
		}
	}
}

func (p *page) working() bool { return p.job != nil && !p.job.Done }

func same(a, b string) bool { return subtle.ConstantTimeCompare([]byte(a), []byte(b)) == 1 }

const keyHeader = "X-Nlink-Key"

func (p *page) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	h := w.Header()
	h.Set("Content-Security-Policy", "default-src 'none'; script-src 'self'; style-src 'self'; connect-src 'self'; "+
		"img-src 'self'; base-uri 'none'; form-action 'none'; frame-ancestors 'none'")
	h.Set("X-Content-Type-Options", "nosniff")
	h.Set("Referrer-Policy", "no-referrer")
	h.Set("Cache-Control", "no-store")
	// Another site can point a name of its own at 127.0.0.1; the browser then says that name here.
	if "http://"+r.Host != p.origin {
		http.Error(w, "not here", http.StatusForbidden)
		return
	}
	if r.Method == http.MethodGet {
		p.file(w, r)
		return
	}
	if r.Method != http.MethodPost {
		http.Error(w, "no", http.StatusMethodNotAllowed)
		return
	}
	if isJapanese(r.Header.Get("Accept-Language")) {
		w = japanesePage{w}
	}
	r.Body = http.MaxBytesReader(w, r.Body, 16<<10)
	origin := r.Header.Get("Origin")
	switch {
	case r.URL.Path == "/ask" && origin == "" && same(r.Header.Get(keyHeader), p.askKey):
		p.askForSSH(w, r)
	case origin != p.origin:
		http.Error(w, "not from here", http.StatusForbidden)
	case r.URL.Path == "/api/open":
		p.open(w, r)
	case !same(r.Header.Get(keyHeader), p.key):
		http.Error(w, "not opened here", http.StatusForbidden)
	default:
		p.api(w, r)
	}
}

func (p *page) file(w http.ResponseWriter, r *http.Request) {
	kinds := map[string]string{"index.html": "text/html", "page.js": "text/javascript", "page.css": "text/css", "icon.svg": "image/svg+xml"}
	name := strings.TrimPrefix(r.URL.Path, "/")
	if name == "" {
		name = "index.html"
	}
	b, err := pageFiles.ReadFile("configpage/" + name)
	if err != nil || kinds[name] == "" {
		http.NotFound(w, r)
		return
	}
	w.Header().Set("Content-Type", kinds[name]+"; charset=utf-8")
	w.Write(b)
}

func reply(w http.ResponseWriter, v any) {
	w.Header().Set("Content-Type", "application/json")
	json.NewEncoder(w).Encode(v)
}

// refuse says what went wrong. The page has words of its own for some codes, and shows the text for the others.
func refuse(w http.ResponseWriter, code, text string) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusBadRequest)
	json.NewEncoder(w).Encode(map[string]string{"code": code, "error": words(w, text)})
}

// japanesePage is a page whose reader has set the browser to Japanese.
type japanesePage struct{ http.ResponseWriter }

func words(w http.ResponseWriter, text string) string {
	if _, ok := w.(japanesePage); ok {
		return japanese(text)
	}
	return text
}

func (p *page) open(w http.ResponseWriter, r *http.Request) {
	var in struct{ Once string }
	json.NewDecoder(r.Body).Decode(&in)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.opened || !same(in.Once, p.once) {
		http.Error(w, "opened already", http.StatusForbidden)
		return
	}
	p.opened, p.seen = true, time.Now()
	reply(w, map[string]string{"key": p.key})
}

func (p *page) api(w http.ResponseWriter, r *http.Request) {
	p.mu.Lock()
	p.seen = time.Now()
	p.mu.Unlock()
	switch r.URL.Path {
	case "/api/logout", "/api/group", "/api/join", "/api/accept": // these change the group, as the job may be doing
		p.mu.Lock()
		busy := p.working()
		p.mu.Unlock()
		if busy {
			refuse(w, "busy", "something else is going on")
			return
		}
	}
	switch r.URL.Path {
	case "/api/state":
		p.state(w)
	case "/api/account":
		p.account(w, r)
	case "/api/check":
		p.check(w, r)
	case "/api/login":
		p.login(w)
	case "/api/logout":
		p.roster.Lock()
		err := logout(r.Context(), io.Discard)
		p.roster.Unlock()
		if err != nil {
			refuse(w, "", err.Error())
			return
		}
		reply(w, struct{}{})
	case "/api/update":
		p.update(w)
	case "/api/update-machines":
		p.updateMachines(w)
	case "/api/add":
		p.add(w, r)
	case "/api/group":
		p.changeGroup(w, r)
	case "/api/join":
		p.join(w, r)
	case "/api/accept":
		p.accept(w, r)
	case "/api/answer":
		p.answered(w, r)
	case "/api/stop":
		p.mu.Lock()
		if p.working() {
			p.job.stop()
		}
		p.mu.Unlock()
		reply(w, struct{}{})
	default:
		http.NotFound(w, r)
	}
}

// state is what can be told without the relay. The page asks for it about once a second.
func (p *page) state(w http.ResponseWriter) {
	c, err := loadConfig()
	if err != nil && !errors.Is(err, errNotSetUp) {
		refuse(w, "", err.Error())
		return
	}
	path, err := loginKeyPath()
	if err != nil {
		refuse(w, "", err.Error())
		return
	}
	_, noKey := os.Stat(path)
	p.mu.Lock()
	defer p.mu.Unlock()
	reply(w, map[string]any{
		"pc":         pcName(),
		"version":    cmp.Or(p.updated, release),
		"newer":      p.newer,
		"loggedIn":   c.Group != "",
		"ownRelay":   c.Group == "" && c.Token != "",
		"hasKey":     noKey == nil,
		"loggingIn":  p.loginStop != nil,
		"loginError": words(w, p.loginError),
		"job":        p.job.in(w),
		"invited":    p.invited.shown(),
	})
}

// account is what the relay knows.
func (p *page) account(w http.ResponseWriter, r *http.Request) {
	c, err := loadConfig()
	if err != nil {
		reply(w, map[string]any{"machines": []known{}})
		return
	}
	var of *pageGroup
	if c.Group != "" { // before the machines, since it brings some
		if of, err = p.groupNow(r.Context(), c); err != nil {
			refuse(w, "", err.Error())
			return
		}
	}
	all, err := knownMachines(r.Context(), c)
	if err != nil {
		refuse(w, "", err.Error())
		return
	}
	var u *monthsUse
	if c.Group != "" {
		u = &monthsUse{}
		if err := c.call(r.Context(), http.MethodGet, "/usage", nil, u); err != nil {
			refuse(w, "", err.Error())
			return
		}
	}
	reply(w, map[string]any{"machines": all, "usage": u, "group": of})
}

// check calls a machine once. The page does it only when told to, since the machine notes each call.
func (p *page) check(w http.ResponseWriter, r *http.Request) {
	var in struct{ Name string }
	json.NewDecoder(r.Body).Decode(&in)
	all, err := loadMachines()
	m, ok := all[in.Name]
	if err != nil || !ok {
		refuse(w, "", "no machine is called "+in.Name)
		return
	}
	c, err := loadConfig()
	if m.Guest != nil {
		c = m.Guest.config()
	} else if err != nil {
		refuse(w, "", err.Error())
		return
	}
	ws, err := c.dialMachine(r.Context(), in.Name, m.ID)
	if err != nil {
		reply(w, map[string]any{"reached": false, "error": words(w, err.Error())})
		return
	}
	ws.CloseNow()
	reply(w, map[string]any{"reached": true})
}

// login gives the page the address to go to. The browser comes back to this page afterwards.
func (p *page) login(w http.ResponseWriter) {
	ctx, stop := context.WithCancel(p.ctx)
	p.mu.Lock()
	if p.loginStop != nil { // the user came back without logging in, and tries again
		p.loginStop()
	}
	p.loginStop, p.loginError = stop, ""
	p.mu.Unlock()

	address := make(chan string, 1)
	ended := make(chan error, 1)
	go func() {
		err := loginFrom(ctx, "", p.origin+"/", func(url string) error { address <- url; return nil }, io.Discard)
		p.mu.Lock()
		if ctx.Err() == nil { // else another login has taken its place
			p.loginStop = nil
			if err != nil {
				p.loginError = err.Error()
			}
		}
		p.mu.Unlock()
		stop()
		ended <- err
	}()
	select {
	case url := <-address:
		reply(w, map[string]string{"url": url})
	case err := <-ended:
		refuse(w, "", fmt.Sprint(err))
	}
}

var (
	validHost  = regexp.MustCompile(`^[A-Za-z0-9_][A-Za-z0-9_.:%-]*$`)
	sshVersion = regexp.MustCompile(`OpenSSH_(?:for_Windows_)?(\d+)\.(\d+)`)
)

// asksElsewhere tells whether this ssh can be made to ask somewhere else than at the terminal (since OpenSSH 8.4).
func asksElsewhere(version string) bool {
	m := sshVersion.FindStringSubmatch(version)
	if m == nil {
		return false
	}
	major, _ := strconv.Atoi(m[1])
	minor, _ := strconv.Atoi(m[2])
	return major > 8 || (major == 8 && minor >= 4)
}

func (p *page) update(w http.ResponseWriter) {
	p.mu.Lock()
	r := p.newer
	p.mu.Unlock()
	if r == nil {
		refuse(w, "", "this computer is up to date ("+release+")")
		return
	}
	p.start(w, "update", "updating", func(j *pageJob) error {
		if err := updateSelf(j.ctx, r); err != nil {
			return err
		}
		all, _ := loadMachines()
		p.mu.Lock()
		defer p.mu.Unlock()
		p.newer, p.updated = nil, r.Version
		j.Name = r.Version
		for _, m := range all {
			j.Machines = j.Machines || m.updatable()
		}
		return nil
	})
}

// updateMachines goes through all of them, and tells of each.
func (p *page) updateMachines(w http.ResponseWriter) {
	p.start(w, "update-machines", "updating", func(j *pageJob) error {
		var said strings.Builder
		err := updateAll(j.ctx, nil, "", &said)
		p.mu.Lock()
		defer p.mu.Unlock()
		j.Said = strings.Split(strings.TrimSpace(said.String()), "\n")
		j.Machines = err != nil // to try again
		return err
	})
}

func (p *page) add(w http.ResponseWriter, r *http.Request) {
	var in struct {
		User, Host, Name, Pass string
		Port                   int
		Switch                 bool
		Code                   bool // by a code, and none of the above but Name and Pass
	}
	if err := json.NewDecoder(r.Body).Decode(&in); err != nil {
		refuse(w, "", err.Error())
		return
	}
	if in.Code {
		in.User, in.Host, in.Port, in.Switch = "", "", 0, false
	}
	o := addOptions{dest: in.Host, port: in.Port, name: in.Name, mode: "always"}
	if o.port == 0 {
		o.port = 22
	}
	if in.Switch {
		o.mode = "switch"
	}
	if in.User != "" {
		o.dest = in.User + "@" + in.Host
	}
	switch {
	case in.User != "" && !validUser.MatchString(in.User):
		refuse(w, "user", "that cannot be a user name")
		return
	case !in.Code && !validHost.MatchString(in.Host) || o.port < 1 || o.port > 65535:
		refuse(w, "host", "that cannot be an address")
		return
	case o.name != "" && checkName(o.name) != nil:
		refuse(w, "name", checkName(o.name).Error())
		return
	}
	c, err := loadOwnerConfig()
	if err != nil {
		refuse(w, "", err.Error())
		return
	}
	version, err := exec.CommandContext(r.Context(), "ssh", "-V").CombinedOutput()
	if err != nil {
		refuse(w, "nossh", "there is no ssh on this computer")
		return
	}
	if !asksElsewhere(string(version)) {
		refuse(w, "oldssh", "this ssh is too old to be used from here: "+strings.TrimSpace(string(version)))
		return
	}

	path, err := loginKeyPath()
	if err == nil {
		if _, serr := os.Stat(path); errors.Is(serr, os.ErrNotExist) {
			err = saveLoginKey(path, in.Pass)
		}
	}
	var pub string
	if err == nil {
		pub, err = ensureLoginKey()
	}
	if err != nil {
		refuse(w, "", err.Error())
		return
	}
	p.start(w, "add", stepConnecting, func(j *pageJob) error {
		var said tail
		step := func(step string) {
			p.mu.Lock()
			j.Step, j.Lines = step, nil
			p.mu.Unlock()
		}
		var name, note string
		var err error
		if in.Code {
			name, note, err = addByCode(j.ctx, c, pub, o, io.MultiWriter(os.Stderr, &said), step, func(code string) {
				lines := addLines(j.ctx, c, code)
				p.mu.Lock()
				j.Lines = lines
				p.mu.Unlock()
			})
		} else {
			name, note, err = addMachine(j.ctx, c, pub, o, io.MultiWriter(os.Stderr, &said), step)
		}
		if err != nil {
			return errors.New(strings.TrimSpace(err.Error() + "\n" + said.String()))
		}
		p.mu.Lock()
		j.Name, j.Note = name, note
		p.mu.Unlock()
		return nil
	})
}

// start does the work beside the page, one at a time. What the work sets of the job it sets under p.mu.
func (p *page) start(w http.ResponseWriter, do, step string, work func(*pageJob) error) {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.working() {
		refuse(w, "busy", "something else is going on")
		return
	}
	ctx, stop := context.WithCancel(p.ctx)
	p.jobs++
	j := &pageJob{ID: p.jobs, Do: do, Step: step, ctx: ctx, stop: stop, asked: map[string]bool{}}
	p.job = j
	go func() {
		defer stop()
		p.roster.Lock()
		err := work(j)
		p.roster.Unlock()
		p.mu.Lock()
		defer p.mu.Unlock()
		j.Done, j.Question, j.Lines = true, nil, nil
		switch {
		case err == nil:
		case ctx.Err() != nil:
			j.Error = "stopped"
		default:
			j.Error = err.Error()
		}
	}()
	reply(w, struct{}{})
}

// tail keeps the end of what is written to it.
type tail struct {
	mu sync.Mutex
	b  []byte
}

func (t *tail) Write(b []byte) (int, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.b = append(t.b, b...)
	t.b = t.b[max(0, len(t.b)-2000):]
	return len(b), nil
}

func (t *tail) String() string {
	t.mu.Lock()
	defer t.mu.Unlock()
	return strings.TrimSpace(strings.ReplaceAll(string(t.b), "\r", ""))
}

var (
	hostPrint  = regexp.MustCompile(`SHA256:[A-Za-z0-9+/]+`)
	errStopped = errors.New("stopped on the page")
)

// ask puts a question on the page and waits for its answer.
func (p *page) ask(ctx context.Context, prompt string) (string, error) {
	p.asking.Lock()
	defer p.asking.Unlock()
	p.mu.Lock()
	if !p.working() || p.job.ctx.Err() != nil {
		p.mu.Unlock()
		return "", errStopped
	}
	j := p.job
	p.questions++
	q := &question{ID: p.questions, Kind: "secret", Text: strings.TrimSpace(prompt), Again: j.asked[prompt], answer: make(chan string, 1)}
	switch {
	case strings.Contains(prompt, "(yes/no"):
		q.Kind, q.Fingerprint = "host", hostPrint.FindString(prompt)
	case prompt == newPassphrase:
		q.Kind = "choose"
	}
	j.asked[prompt] = true
	j.Question = q
	p.mu.Unlock()
	defer func() {
		p.mu.Lock()
		if j.Question == q {
			j.Question = nil
		}
		p.mu.Unlock()
	}()
	select {
	case a := <-q.answer:
		return a, nil
	case <-j.ctx.Done():
	case <-ctx.Done():
	}
	return "", errStopped
}

func (p *page) answered(w http.ResponseWriter, r *http.Request) {
	var in struct {
		ID     int
		Answer string
	}
	json.NewDecoder(r.Body).Decode(&in)
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.job == nil || p.job.Question == nil || p.job.Question.ID != in.ID || strings.ContainsAny(in.Answer, "\r\n") {
		refuse(w, "", "that question is over")
		return
	}
	p.job.Question.answer <- in.Answer
	p.job.Question = nil
	reply(w, struct{}{})
}

// What tells the program that ssh starts to ask where the page is.
const (
	askPageEnv = "NLINK_ASK_PAGE"
	askKeyEnv  = "NLINK_ASK_KEY"
)

func (p *page) askEnv(self string) []string {
	return []string{"SSH_ASKPASS=" + self, "SSH_ASKPASS_REQUIRE=force", askPageEnv + "=" + p.origin, askKeyEnv + "=" + p.askKey}
}

func (p *page) askForSSH(w http.ResponseWriter, r *http.Request) {
	prompt, err := io.ReadAll(r.Body)
	if err != nil {
		return
	}
	a, err := p.ask(r.Context(), string(prompt))
	if err != nil {
		http.Error(w, err.Error(), http.StatusForbidden)
		return
	}
	io.WriteString(w, a)
}

// answerFromPage prints what was answered on the page, if ssh started this program to ask something. ssh's
// ProxyCommand has the same environment, but passes no single argument with a space in it.
func answerFromPage(args []string) bool {
	origin := os.Getenv(askPageEnv)
	if origin == "" || len(args) != 1 || !strings.Contains(args[0], " ") {
		return false
	}
	req, err := http.NewRequest(http.MethodPost, origin+"/ask", strings.NewReader(args[0]))
	if err != nil {
		os.Exit(1)
	}
	req.Header.Set(keyHeader, os.Getenv(askKeyEnv))
	res, err := http.DefaultClient.Do(req)
	if err != nil {
		os.Exit(1)
	}
	defer res.Body.Close()
	b, err := io.ReadAll(res.Body)
	if err != nil || res.StatusCode != http.StatusOK {
		os.Exit(1)
	}
	fmt.Println(string(b))
	return true
}
