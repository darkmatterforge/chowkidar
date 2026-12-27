package probe

import (
	"cmp"
	"context"
	"errors"
	"net"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"golang.org/x/net/icmp"
	"golang.org/x/net/ipv4"

	"chowkidar/internal/script"
)

const (
	pings    = 4
	pingWait = time.Second
)

// ping sends a few echo requests. Rules: loss, and faster for the average.
func ping(ctx context.Context, t Target, _ *http.Client, s *seen) error {
	ips, err := net.DefaultResolver.LookupIP(ctx, "ip4", t.Address)
	if err != nil {
		return err
	}
	conn, to, err := echoSocket(ips[0])
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	var back int
	var total time.Duration
	buf := make([]byte, 1500)
	for i := range pings {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		msg := icmp.Message{Type: ipv4.ICMPTypeEcho, Body: &icmp.Echo{ID: os.Getpid() & 0xffff, Seq: i, Data: []byte("chowkidar")}}
		raw, err := msg.Marshal(nil)
		if err != nil {
			return err
		}
		began := time.Now()
		if _, err := conn.WriteTo(raw, to); err != nil {
			return err
		}
		_ = conn.SetReadDeadline(began.Add(pingWait))
		for {
			n, _, err := conn.ReadFrom(buf)
			if err != nil {
				break // lost
			}
			m, err := icmp.ParseMessage(ipv4.ICMPTypeEcho.Protocol(), buf[:n])
			if err != nil || m.Type != ipv4.ICMPTypeEchoReply {
				continue
			}
			if e, ok := m.Body.(*icmp.Echo); ok && e.Seq == i {
				back++
				total += time.Since(began)
				break
			}
		}
	}
	s.fact("Lost", "%d of %d", pings-back, pings)
	if back == 0 {
		s.fail("it doesn't answer")
		return nil
	}
	s.fact("Round trip", "%s", short(total/time.Duration(back)))
	s.under("loss", "lost packets", 100*float64(pings-back)/pings, "%")
	s.within("roundtrip", "the round trip", total/time.Duration(back))
	return nil
}

// echoSocket opens the kind of socket this machine lets us use.
func echoSocket(ip net.IP) (*icmp.PacketConn, net.Addr, error) {
	conn, err := icmp.ListenPacket("udp4", "0.0.0.0")
	if err == nil {
		return conn, &net.UDPAddr{IP: ip}, nil
	}
	if conn, err = icmp.ListenPacket("ip4:icmp", "0.0.0.0"); err != nil {
		return nil, nil, errors.New("the system doesn't let Chowkidar ping")
	}
	return conn, &net.IPAddr{IP: ip}, nil
}

// ownScript runs a person's script. Rules: exit, output.
func ownScript(ctx context.Context, t Target, _ *http.Client, s *seen) error {
	r, err := script.Run(ctx, t.Script, nil)
	if err != nil {
		return err
	}
	s.fact("Exit code", "%d", r.Code)
	s.fact("Printed", "%s", r.Last())
	want := 0
	if v, on := s.want("exit"); on {
		if want, err = strconv.Atoi(v); err != nil {
			s.fail("the exit code %q isn't a number", v)
		}
	}
	if r.Code != want {
		s.fail("%s", cmp.Or(r.Last(), "it ended with code "+strconv.Itoa(r.Code)))
	}
	if text, on := s.want("output"); on && !strings.Contains(r.Output, text) {
		s.fail("it didn't print %q", text)
	}
	return nil
}

// heartbeat waits for a job to report in. Rules: every, or by for a time of day; said.
func heartbeat(_ context.Context, t Target, _ *http.Client, s *seen) error {
	if t.Last.IsZero() {
		s.fact("Last signal", "none yet")
		return nil // it gets its first chance before it can be late
	}
	zone := t.Zone
	if zone == nil {
		zone = time.UTC
	}
	now, last := time.Now().In(zone), t.Last.In(zone)
	s.fact("Last signal", "%s", last.Format("Mon 2 Jan 15:04"))
	if by, on := s.want("by"); on {
		at, err := time.Parse("15:04", by)
		if err != nil {
			s.fail("%q isn't a time of day", by)
			return nil
		}
		due := time.Date(now.Year(), now.Month(), now.Day(), at.Hour(), at.Minute(), 0, 0, zone)
		if now.Before(due) {
			due = due.AddDate(0, 0, -1)
		}
		if last.Before(due.AddDate(0, 0, -1)) {
			s.fail("no signal since %s", last.Format("Mon 2 Jan 15:04"))
		}
	}
	if v, on := s.want("every"); on {
		if gap, err := Length(v); err != nil {
			s.fail("%q isn't a time", v)
		} else if now.Sub(last) > gap {
			s.fail("no signal for %s", short(now.Sub(last)))
		}
	}
	if _, on := s.want("said"); on && !t.LastOK {
		s.fail("the job said it failed")
	}
	return nil
}
