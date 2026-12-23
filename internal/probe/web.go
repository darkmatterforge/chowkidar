package probe

import (
	"context"
	"crypto/tls"
	"encoding/json"
	"fmt"
	"io"
	"net"
	"net/http"
	"slices"
	"strconv"
	"strings"
	"time"
)

const pageLimit = 1 << 20

// website asks for a page. Rules: status, contains, json, cert.
func website(ctx context.Context, t Target, web *http.Client, s *seen) error {
	address := t.Address
	if !strings.Contains(address, "://") {
		address = "https://" + address
	}
	req, err := http.NewRequestWithContext(ctx, strings.ToUpper(or(t.Method, "GET")), address, nil)
	if err != nil {
		return err
	}
	req.Header.Set("User-Agent", "Chowkidar")
	switch {
	case t.Token != "":
		req.Header.Set("Authorization", "Bearer "+t.Token)
	case t.User != "":
		req.SetBasicAuth(t.User, t.Password)
	}
	if t.SkipVerify {
		own := *web
		own.Transport = &http.Transport{TLSClientConfig: &tls.Config{InsecureSkipVerify: true}} // #nosec G402 -- a setting, off by default
		web = &own
	}
	res, err := web.Do(req)
	if err != nil {
		return err
	}
	defer func() { _ = res.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(res.Body, pageLimit))
	if err != nil {
		return err
	}
	s.fact("Status code", "%d", res.StatusCode)
	codes, on := s.want("status")
	if !on {
		codes = "200-399"
	}
	if !inRanges(res.StatusCode, codes) {
		s.fail("it answered with status %d", res.StatusCode)
	}
	if text, on := s.want("contains"); on && !strings.Contains(string(body), text) {
		s.fail("the page doesn't contain %q", text)
	}
	if rule, on := s.want("json"); on {
		jsonRule(body, rule, s)
	}
	if res.TLS != nil && len(res.TLS.PeerCertificates) > 0 {
		certLeft(res.TLS.PeerCertificates[0].NotAfter, s)
	}
	return nil
}

// inRanges reads codes such as "200-299, 301" or "200 to 299".
func inRanges(code int, ranges string) bool {
	for part := range strings.SplitSeq(strings.ReplaceAll(ranges, "to", "-"), ",") {
		low, high, isRange := strings.Cut(strings.ReplaceAll(part, " ", ""), "-")
		if !isRange {
			high = low
		}
		a, errA := strconv.Atoi(low)
		b, errB := strconv.Atoi(high)
		if errA == nil && errB == nil && code >= a && code <= b {
			return true
		}
	}
	return false
}

// jsonRule checks one value, written like $.status = ok or $.items[0].id = 7.
func jsonRule(body []byte, rule string, s *seen) {
	path, want, ok := strings.Cut(rule, "=")
	path, want = strings.TrimSpace(path), strings.TrimSpace(want)
	if !ok {
		s.fail("the JSON rule %q needs an = in it", rule)
		return
	}
	var v any
	if json.Unmarshal(body, &v) != nil {
		s.fail("the answer isn't JSON")
		return
	}
	for step := range strings.FieldsFuncSeq(strings.TrimPrefix(path, "$"), func(r rune) bool { return strings.ContainsRune(".[]\"'", r) }) {
		switch in := v.(type) {
		case map[string]any:
			v = in[step]
		case []any:
			i, err := strconv.Atoi(step)
			if err != nil || i < 0 || i >= len(in) {
				v = nil
			} else {
				v = in[i]
			}
		default:
			v = nil
		}
	}
	got := fmt.Sprint(v)
	if n, ok := v.(float64); ok {
		got = strconv.FormatFloat(n, 'f', -1, 64)
	}
	if v == nil {
		got = "missing"
	}
	s.fact(path, "%s", got)
	if got != want {
		s.fail("%s is %s, not %s", path, got, want)
	}
}

// certificate looks only at the certificate. Rules: cert, name.
func certificate(ctx context.Context, t Target, _ *http.Client, s *seen) error {
	host, p := split(t.Address, or(t.Port, "443"))
	// The certificate is judged below, so that one that ran out can still be read.
	d := tls.Dialer{Config: &tls.Config{ServerName: host, InsecureSkipVerify: true, MinVersion: tls.VersionTLS10}} // #nosec G402
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(host, p))
	if err != nil {
		return err
	}
	defer func() { _ = conn.Close() }()
	c := conn.(*tls.Conn).ConnectionState().PeerCertificates[0]
	s.fact("Issued by", "%s", or(strings.Join(c.Issuer.Organization, ", "), c.Issuer.CommonName))
	if _, on := s.want("name"); on {
		if err := c.VerifyHostname(host); err != nil {
			s.fail("the certificate isn't for %s", host)
		}
	}
	certLeft(c.NotAfter, s)
	return nil
}

func certLeft(until time.Time, s *seen) {
	left := time.Until(until)
	s.fact("Certificate", "%s left", short(max(left, 0)))
	if left <= 0 {
		s.fail("the certificate ran out")
		return
	}
	if v, on := s.want("cert"); on {
		if least, err := Length(v); err != nil {
			s.fail("the limit for the certificate, %q, isn't a time", v)
		} else if left < least {
			s.fail("the certificate runs out in %s", short(left))
		}
	}
}

// port sees whether something accepts a connection.
func port(ctx context.Context, t Target, _ *http.Client, s *seen) error {
	host, p := split(t.Address, t.Port)
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, p))
	if err != nil {
		return err
	}
	s.fact("Port "+p, "open")
	return conn.Close()
}

// dns looks a name up. Rule: gives.
func dns(ctx context.Context, t Target, _ *http.Client, s *seen) error {
	r := net.DefaultResolver
	if t.Server != "" {
		host, p := split(t.Server, "53")
		r = &net.Resolver{PreferGo: true, Dial: func(ctx context.Context, network, _ string) (net.Conn, error) {
			return (&net.Dialer{}).DialContext(ctx, network, net.JoinHostPort(host, p))
		}}
	}
	var got []string
	var err error
	switch strings.ToUpper(or(t.Record, "A")) {
	case "A", "AAAA":
		var ips []net.IP
		network := map[bool]string{true: "ip6", false: "ip4"}[strings.EqualFold(t.Record, "AAAA")]
		ips, err = r.LookupIP(ctx, network, t.Address)
		for _, ip := range ips {
			got = append(got, ip.String())
		}
	case "CNAME":
		var name string
		name, err = r.LookupCNAME(ctx, t.Address)
		got = []string{strings.TrimSuffix(name, ".")}
	case "MX":
		var list []*net.MX
		list, err = r.LookupMX(ctx, t.Address)
		for _, m := range list {
			got = append(got, strings.TrimSuffix(m.Host, "."))
		}
	case "TXT":
		got, err = r.LookupTXT(ctx, t.Address)
	default:
		return fmt.Errorf("%s records can't be looked up", t.Record)
	}
	if err != nil {
		return err
	}
	s.fact("Gives", "%s", strings.Join(got, ", "))
	if want, on := s.want("gives"); on && !slices.Contains(got, want) {
		s.fail("it gives %s, not %s", or(strings.Join(got, ", "), "nothing"), want)
	}
	return nil
}

func split(address, p string) (host, port string) {
	if h, own, err := net.SplitHostPort(address); err == nil {
		return h, own
	}
	return address, p
}

func or(v, other string) string {
	if v == "" {
		return other
	}
	return v
}
