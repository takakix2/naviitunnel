package main

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strings"
	"time"
)

// A machine is known to the relay by the hash of its own public key. Its name is only what the caller calls it.

var (
	validID   = regexp.MustCompile(`^[0-9a-f]{64}$`)
	validName = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,62}$`)
)

type machine struct {
	ID string `json:"id"`
	// Learned by add, on the machine's own network.
	User    string `json:"user,omitempty"`
	HostKey string `json:"hostKey,omitempty"`
	// Set for a machine somebody else invited us to; then it is not in our account.
	Guest *guestPass `json:"guest,omitempty"`
	// It came with the group, and goes with it.
	Group bool `json:"group,omitempty"`
}

func knownHostsPath() (string, error) {
	dir, err := stateDir()
	return filepath.Join(dir, "known_hosts"), err
}

func badName(name string) error {
	return fmt.Errorf("%q cannot be a name: use a-z, 0-9, '.', '_', '-'", name)
}

// checkName is for a machine: typing  nlink NAME  must reach it.
func checkName(name string) error {
	if !validName.MatchString(name) {
		return badName(name)
	}
	if slices.Contains(commands, name) {
		return fmt.Errorf("%q cannot be a name: it is a command", name)
	}
	return nil
}

func machinesPath() (string, error) {
	dir, err := stateDir()
	return filepath.Join(dir, "machines.json"), err
}

func loadMachines() (map[string]machine, error) {
	path, err := machinesPath()
	if err != nil {
		return nil, err
	}
	all := map[string]machine{}
	b, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return all, nil
	}
	if err != nil {
		return nil, err
	}
	if err := json.Unmarshal(b, &all); err != nil {
		return nil, fmt.Errorf("%s: %w", path, err)
	}
	return all, nil
}

func saveMachines(all map[string]machine) error {
	path, err := machinesPath()
	if err != nil {
		return err
	}
	b, err := json.MarshalIndent(all, "", "  ")
	if err != nil {
		return err
	}
	// known_hosts is only ever made from the list, so the two cannot disagree.
	known, err := knownHostsPath()
	if err != nil {
		return err
	}
	var lines strings.Builder
	for _, m := range all {
		if m.HostKey != "" {
			fmt.Fprintf(&lines, "%s %s\n", m.ID, m.HostKey)
		}
	}
	if err := writePrivate(known, []byte(lines.String())); err != nil {
		return err
	}
	return writePrivate(path, append(b, '\n'))
}

// knownAs is what we have about the machine called name, if that is still the one with this id.
func knownAs(name, id string) (machine, error) {
	all, err := loadMachines()
	if m := all[name]; m.ID == id {
		return m, err
	}
	return machine{ID: id}, err
}

func enroll(ctx context.Context, c config, name, id string) error {
	m, err := knownAs(name, id)
	if err != nil {
		return err
	}
	return enrollMachine(ctx, c, name, m, nil)
}

// enrollByProof is enroll after a login, for a machine that add did not put there.
func enrollByProof(ctx context.Context, c config, name string, in io.Reader, say io.Writer) error {
	if err := checkName(name); err != nil {
		return err
	}
	fmt.Fprintf(say, "On the machine, within 5 minutes, run:\n\n  nlink prove %s %d\n\nand paste what it prints: ",
		c.Group, time.Now().Unix())
	b, err := io.ReadAll(io.LimitReader(lineReader{in}, 4096))
	if err != nil {
		return err
	}
	var proof ownProof
	if err := json.Unmarshal(b, &proof); err != nil {
		return errors.New("that is not what  nlink prove  prints")
	}
	id, err := proof.id()
	if err != nil {
		return err
	}
	m, err := knownAs(name, id)
	if err != nil {
		return err
	}
	return enrollMachine(ctx, c, name, m, &proof)
}

// enrollMachine takes the machine's proof after a login, and none with a token.
func enrollMachine(ctx context.Context, c config, name string, m machine, proof *ownProof) error {
	if err := checkName(name); err != nil {
		return err
	}
	if !validID.MatchString(m.ID) {
		return errors.New("that is not a machine id:  nlink setup --machine  prints it")
	}
	all, err := loadMachines()
	if err != nil {
		return err
	}
	if old, ok := all[name]; ok && old.ID != m.ID {
		return fmt.Errorf("%s is already another machine; pick another name, or  nlink forget %s  first", name, name)
	}
	if proof != nil {
		err = c.admit(ctx, name, m.ID, proof)
	} else {
		err = c.setEnrolled(ctx, m.ID, true)
	}
	if err != nil {
		return err
	}
	all[name] = m
	return saveMachines(all)
}

// forget keeps the name until the relay has agreed, so a failure can be tried again.
func forget(ctx context.Context, c config, name string) error {
	all, err := loadMachines()
	if err != nil {
		return err
	}
	m, ok := all[name]
	if !ok {
		return fmt.Errorf("no machine is called %s", name)
	}
	// A machine that moved to another group is not ours to shut out; the name goes all the same.
	if c.Group != "" {
		g, err := openGroup(ctx, c)
		if err == nil {
			err = g.mayManage()
		}
		if err != nil {
			return err
		}
		if _, ours := g.r.Machines[m.ID]; ours {
			if err := g.put(ctx, g.key, rosterEntry{Do: "remove-machine", Machine: m.ID}); err != nil {
				return err
			}
			if err := g.held.bring(name, m); err != nil {
				fmt.Fprintf(stderr, "%s does not know of this yet: %v\n", name, err)
			}
		}
	}
	if err := c.setEnrolled(ctx, m.ID, false); err != nil && !errors.Is(err, errNotYours) {
		return err
	}
	for n, other := range all {
		if other.ID == m.ID {
			delete(all, n)
		}
	}
	return saveMachines(all)
}

func enrollCommand(ctx context.Context, args []string) error {
	if len(args) < 1 {
		return errors.New(usage)
	}
	c, err := loadOwnerConfig()
	if err != nil {
		return err
	}
	switch {
	case c.Group != "" && len(args) != 1:
		return errors.New("after a login:  nlink enroll NAME")
	case c.Group != "":
		err = enrollByProof(ctx, c, args[0], os.Stdin, stderr)
	case len(args) != 2:
		return errors.New(usage)
	default:
		err = enroll(ctx, c, args[0], args[1])
	}
	if err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s may wait at the relay now\n", args[0])
	return nil
}

func forgetCommand(ctx context.Context, args []string) error {
	if len(args) != 1 {
		return errors.New(usage)
	}
	if gone, err := leave(args[0]); gone || err != nil {
		return err
	}
	c, err := loadOwnerConfig()
	if err != nil {
		return err
	}
	if err := forget(ctx, c, args[0]); err != nil {
		return err
	}
	fmt.Fprintf(stdout, "%s can no longer be reached\n", args[0])
	return nil
}
