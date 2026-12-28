package main

// How the two sides of a connection reach each other without the relay: each finds out under which addresses it can be
// seen, tells the other through the relay, and both send at once so that the routers between them let it in. What goes
// over it is QUIC. See link.go for how an open connection moves to it.

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"crypto/tls"
	"crypto/x509"
	"encoding/binary"
	"encoding/hex"
	"errors"
	"math/big"
	"net"
	"net/netip"
	"os"
	"slices"
	"time"

	"github.com/quic-go/quic-go"
)

// offer is what one side tells the other.
type offer struct {
	Addrs []string `json:"addrs"`
	Print string   `json:"print"` // SHA-256 of the certificate it will show, made for this connection only
}

const (
	maxAddrs   = 8
	directTime = 10 * time.Second // for the whole attempt; the connection is in use through the relay meanwhile
)

// directOff is for when something is wrong with it.
func directOff() bool { return os.Getenv("NLINK_DIRECT") == "off" }

var directConfig = &quic.Config{
	HandshakeIdleTimeout:           5 * time.Second,
	MaxIdleTimeout:                 60 * time.Second,
	KeepAlivePeriod:                10 * time.Second, // routers forget a silent UDP connection soon
	MaxIncomingStreams:             1,
	MaxIncomingUniStreams:          -1,
	InitialStreamReceiveWindow:     1 << 20,
	InitialConnectionReceiveWindow: 1 << 20,
	MaxStreamReceiveWindow:         16 << 20,
	MaxConnectionReceiveWindow:     16 << 20,
}

// endpoint is this side's UDP socket. The same one asks for its address, opens the way and carries the connection: the
// number a router gives it is good for this socket only.
type endpoint struct {
	udp  *net.UDPConn
	tr   *quic.Transport
	cert tls.Certificate
	mine offer
}

// newEndpoint opens a socket and finds its addresses; without private ones if the other side is not to know them.
func newEndpoint(ctx context.Context, private bool) (*endpoint, error) {
	os.Setenv("QUIC_GO_DISABLE_RECEIVE_BUFFER_WARNING", "true") // it would be printed into somebody's terminal
	cert, print, err := throwawayCert()
	if err != nil {
		return nil, err
	}
	udp, err := net.ListenUDP("udp", nil)
	if err != nil {
		return nil, err
	}
	e := &endpoint{udp: udp, tr: &quic.Transport{Conn: udp}, cert: cert, mine: offer{Print: print}}
	port := udp.LocalAddr().(*net.UDPAddr).AddrPort().Port()
	for _, a := range outwardAddrs() {
		if private || !a.IsPrivate() {
			e.mine.Addrs = append(e.mine.Addrs, netip.AddrPortFrom(a, port).String())
		}
	}
	if a, err := askSTUN(ctx, udp); err == nil && !slices.Contains(e.mine.Addrs, a.String()) {
		e.mine.Addrs = append(e.mine.Addrs, a.String())
	}
	return e, nil
}

func (e *endpoint) close() {
	e.tr.Close()
	e.udp.Close()
}

// outwardAddrs are the addresses this computer uses towards the internet, over IPv4 and IPv6. Nothing is sent.
var outwardAddrs = func() []netip.Addr {
	var all []netip.Addr
	for network, to := range map[string]string{"udp4": "1.1.1.1:53", "udp6": "[2606:4700:4700::1111]:53"} {
		c, err := net.Dial(network, to)
		if err != nil {
			continue
		}
		all = append(all, c.LocalAddr().(*net.UDPAddr).AddrPort().Addr().Unmap())
		c.Close()
	}
	return all
}

// worthTrying keeps the addresses that can be another computer's. A guest does not get to name private ones: the
// machine would send to its neighbours for them.
func (o offer) worthTrying(private bool) []*net.UDPAddr {
	var all []*net.UDPAddr
	for _, s := range o.Addrs[:min(len(o.Addrs), maxAddrs)] {
		ap, err := netip.ParseAddrPort(s)
		if err != nil || ap.Port() < 1024 || ap.Addr().Zone() != "" {
			continue
		}
		if a := ap.Addr().Unmap(); a.IsGlobalUnicast() && (private || !a.IsPrivate()) {
			all = append(all, net.UDPAddrFromAddrPort(netip.AddrPortFrom(a, ap.Port())))
		}
	}
	return all
}

// call tries all addresses of the machine at once, and keeps the first that answers.
func (e *endpoint) call(ctx context.Context, theirs offer, private bool) (*quic.Conn, *quic.Stream, error) {
	to := theirs.worthTrying(private)
	won := make(chan *quic.Conn)
	lost := make(chan struct{}, len(to))
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	for _, a := range to {
		go func() {
			q, err := e.tr.Dial(ctx, a, e.tls(theirs), directConfig)
			if err != nil {
				lost <- struct{}{}
				return
			}
			select {
			case won <- q:
			case <-ctx.Done():
				q.CloseWithError(0, "")
			}
		}()
	}
	for range to {
		select {
		case q := <-won:
			// The machine takes the connection that has a stream, and sees the stream only once something is in it.
			s, err := q.OpenStreamSync(ctx)
			if err == nil {
				_, err = s.Write([]byte{0})
			}
			return q, s, err
		case <-lost:
		}
	}
	return nil, nil, errors.New("no address of the machine answered")
}

// answer lets the caller in. More than one of the addresses may get through; which one is used is the caller's choice.
func (e *endpoint) answer(ctx context.Context, theirs offer, private bool, tell func() error) (*quic.Conn, *quic.Stream, error) {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	l, err := e.tr.Listen(e.tls(theirs), directConfig)
	if err != nil {
		return nil, nil, err
	}
	defer l.Close()
	if err := tell(); err != nil {
		return nil, nil, err
	}
	go e.knock(ctx, theirs.worthTrying(private))
	type taken struct {
		q *quic.Conn
		s *quic.Stream
	}
	used := make(chan taken)
	go func() {
		for {
			q, err := l.Accept(ctx)
			if err != nil {
				return
			}
			go func() {
				s, err := q.AcceptStream(ctx)
				if err == nil {
					_, err = s.Read(make([]byte, 1))
				}
				if err != nil {
					q.CloseWithError(0, "")
					return
				}
				select {
				case used <- taken{q, s}:
				case <-ctx.Done():
					q.CloseWithError(0, "")
				}
			}()
		}
	}()
	select {
	case u := <-used:
		return u.q, u.s, nil
	case <-ctx.Done():
		return nil, nil, ctx.Err()
	}
}

// knock makes this side's router expect the caller. The packets say nothing, and QUIC ignores them.
func (e *endpoint) knock(ctx context.Context, at []*net.UDPAddr) {
	for range 25 {
		for _, a := range at {
			e.tr.WriteTo([]byte{0}, a)
		}
		select {
		case <-ctx.Done():
			return
		case <-time.After(200 * time.Millisecond):
		}
	}
}

func throwawayCert() (tls.Certificate, string, error) {
	pub, key, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return tls.Certificate{}, "", err
	}
	t := &x509.Certificate{SerialNumber: big.NewInt(1)} // the dates are not looked at: a machine's clock may be wrong
	der, err := x509.CreateCertificate(rand.Reader, t, t, pub, key)
	return tls.Certificate{Certificate: [][]byte{der}, PrivateKey: key}, fingerprint(der), err
}

func fingerprint(der []byte) string {
	h := sha256.Sum256(der)
	return hex.EncodeToString(h[:])
}

// tls accepts the certificate the other side announced, and no other. ssh inside checks the keys that matter.
func (e *endpoint) tls(theirs offer) *tls.Config {
	return &tls.Config{
		Certificates:           []tls.Certificate{e.cert},
		NextProtos:             []string{"nlink"},
		MinVersion:             tls.VersionTLS13,
		ClientAuth:             tls.RequireAnyClientCert,
		InsecureSkipVerify:     true, // for VerifyConnection to decide
		SessionTicketsDisabled: true,
		VerifyConnection: func(s tls.ConnectionState) error {
			if len(s.PeerCertificates) != 1 || fingerprint(s.PeerCertificates[0].Raw) != theirs.Print {
				return errors.New("not the certificate that was announced")
			}
			return nil
		},
	}
}

var stunServer = "stun.cloudflare.com:3478"

// askSTUN asks a server on the internet from which IPv4 address and port this socket is seen (RFC 8489).
func askSTUN(ctx context.Context, udp *net.UDPConn) (netip.AddrPort, error) {
	var none netip.AddrPort
	if stunServer == "" {
		return none, errors.New("there is no STUN server")
	}
	ctx, cancel := context.WithTimeout(ctx, 1200*time.Millisecond)
	defer cancel()
	ips, err := net.DefaultResolver.LookupNetIP(ctx, "ip4", hostOf(stunServer))
	if err != nil || len(ips) == 0 {
		return none, errors.New("the STUN server's name could not be looked up")
	}
	port, err := net.DefaultResolver.LookupPort(ctx, "udp", portOf(stunServer))
	if err != nil {
		return none, err
	}
	to := net.UDPAddrFromAddrPort(netip.AddrPortFrom(ips[0].Unmap(), uint16(port)))
	req := make([]byte, 20)
	binary.BigEndian.PutUint16(req, 1) // binding request
	binary.BigEndian.PutUint32(req[4:], stunCookie)
	rand.Read(req[8:])
	defer udp.SetReadDeadline(time.Time{})
	b := make([]byte, 1500)
	for ctx.Err() == nil {
		if _, err := udp.WriteToUDP(req, to); err != nil {
			return none, err
		}
		udp.SetReadDeadline(time.Now().Add(400 * time.Millisecond))
		if n, _, err := udp.ReadFromUDP(b); err == nil {
			if a, ok := readSTUN(b[:n], req[4:]); ok {
				return a, nil
			}
		}
	}
	return none, errors.New("the STUN server did not answer")
}

const stunCookie = 0x2112A442

// readSTUN finds XOR-MAPPED-ADDRESS in the answer to the request with this cookie and number.
func readSTUN(b, id []byte) (netip.AddrPort, bool) {
	if len(b) < 20 || binary.BigEndian.Uint16(b) != 0x0101 || string(b[4:20]) != string(id) {
		return netip.AddrPort{}, false
	}
	for b = b[20:]; len(b) >= 4; {
		kind, size := binary.BigEndian.Uint16(b), int(binary.BigEndian.Uint16(b[2:]))
		if len(b) < 4+size {
			break
		}
		if v := b[4 : 4+size]; kind == 0x0020 && size == 8 && v[1] == 1 {
			ip := binary.BigEndian.Uint32(v[4:]) ^ stunCookie
			port := binary.BigEndian.Uint16(v[2:]) ^ stunCookie>>16
			return netip.AddrPortFrom(netip.AddrFrom4([4]byte{byte(ip >> 24), byte(ip >> 16), byte(ip >> 8), byte(ip)}), port), true
		}
		b = b[min(len(b), 4+(size+3)/4*4):]
	}
	return netip.AddrPort{}, false
}

func hostOf(addr string) string { h, _, _ := net.SplitHostPort(addr); return h }
func portOf(addr string) string { _, p, _ := net.SplitHostPort(addr); return p }
