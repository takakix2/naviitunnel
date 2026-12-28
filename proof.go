package main

// How a machine says whose it may be.

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"strconv"
)

// prove runs on a machine: it prints the proof that enrollByProof asks for.
func prove(args []string, out io.Writer) error {
	if len(args) != 2 {
		return errors.New("usage: nlink prove GROUP TIME")
	}
	ts, err := strconv.ParseInt(args[1], 10, 64)
	if err != nil {
		return errors.New("usage: nlink prove GROUP TIME")
	}
	dir, err := linkDir()
	if err != nil {
		return err
	}
	// As with add: someone who came in from outside does not get to say whose the machine is.
	if throughRelay(os.Getenv("SSH_CONNECTION"), ownPort(dir)) {
		return errors.New("this login came through the relay; run this from the machine's own network")
	}
	c, err := loadConfig()
	if err != nil {
		return err
	}
	key, err := loadKey()
	if err != nil {
		return err
	}
	proof, err := proveOwner(key, c.Relay, args[0], ts)
	if err != nil {
		return err
	}
	return json.NewEncoder(out).Encode(proof)
}

// ownProof is a machine saying whose it may be. It is made on the machine's own network and shown to the relay.
type ownProof struct {
	Key string `json:"key"`
	TS  int64  `json:"ts"` // the asking computer's clock: a machine's may be wrong
	Sig string `json:"sig"`
}

func ownStatement(host, group string, ts int64) []byte {
	return fmt.Appendf(nil, "naviilink own v1\n%s\n%s\n%d", host, group, ts)
}

// proveOwner is the machine's signature that group may have it.
func proveOwner(key ed25519.PrivateKey, relay, group string, ts int64) (*ownProof, error) {
	if !validGroup.MatchString(group) {
		return nil, errors.New("that is not a group")
	}
	host, err := relayHost(relay)
	if err != nil {
		return nil, err
	}
	return &ownProof{
		Key: b64(key.Public().(ed25519.PublicKey)),
		TS:  ts,
		Sig: b64(ed25519.Sign(key, ownStatement(host, group, ts))),
	}, nil
}

// id is the machine that signed the proof.
func (p *ownProof) id() (string, error) {
	raw, err := base64.StdEncoding.DecodeString(p.Key)
	if err != nil || len(raw) != ed25519.PublicKeySize {
		return "", errors.New("that is not a machine's proof")
	}
	return idOf(raw), nil
}
