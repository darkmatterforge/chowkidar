package send

import (
	"bytes"
	"context"
	"crypto"
	"crypto/rand"
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"errors"
	"fmt"
	"mime"
	"mime/quotedprintable"
	"net"
	"net/mail"
	"net/smtp"
	"strings"
	"time"

	"github.com/emersion/go-msgauth/dkim"
)

// email sends through your own mail server.
type email struct {
	noEdit
	details
}

func (e email) Post(ctx context.Context, m Message) (string, error) {
	from, to, err := e.people()
	if err != nil {
		return "", err
	}
	raw, err := e.write(from, m)
	if err != nil {
		return "", err
	}
	return "", e.deliver(ctx, from, to, raw)
}

// people reads who it is from and everyone it goes to.
func (e email) people() (from *mail.Address, to []string, err error) {
	sender := e.get("from")
	if sender == "" {
		sender = e.get("username")
	}
	if !strings.Contains(sender, "@") {
		sender = "chowkidar@" + e.get("host")
	}
	if from, err = mail.ParseAddress(sender); err != nil {
		return nil, nil, fmt.Errorf("the From address %q can't be read", sender)
	}
	for _, field := range []string{"to", "cc", "bcc"} {
		if e.get(field) == "" {
			continue
		}
		list, err := mail.ParseAddressList(e.get(field))
		if err != nil {
			return nil, nil, fmt.Errorf("the addresses in %s can't be read", field)
		}
		for _, a := range list {
			to = append(to, a.Address)
		}
	}
	return from, to, nil
}

// write makes the mail itself, signed when there is a key for it.
func (e email) write(from *mail.Address, m Message) ([]byte, error) {
	subject := m.Title
	if own := e.get("customSubject"); own != "" {
		subject = strings.NewReplacer("{{NAME}}", m.Title, "{{TITLE}}", m.Title).Replace(own)
	}
	var b bytes.Buffer
	header := func(k, v string) {
		if v != "" {
			fmt.Fprintf(&b, "%s: %s\r\n", k, strings.NewReplacer("\r", "", "\n", " ").Replace(v))
		}
	}
	_, domain, _ := strings.Cut(from.Address, "@")
	header("From", from.String())
	header("To", e.get("to"))
	header("Cc", e.get("cc"))
	header("Subject", mime.QEncoding.Encode("utf-8", subject))
	header("Date", time.Now().Format(time.RFC1123Z))
	header("Message-ID", "<"+rand.Text()+"@"+domain+">")
	header("MIME-Version", "1.0")
	header("Content-Type", "text/plain; charset=utf-8")
	header("Content-Transfer-Encoding", "quoted-printable")
	b.WriteString("\r\n")
	text := m.Title + "\n\n" + m.Text
	for _, l := range m.links() {
		text += "\n\n" + l.name + ": " + l.to
	}
	q := quotedprintable.NewWriter(&b)
	_, _ = q.Write([]byte(text)) // a buffer never fails
	_ = q.Close()
	if e.get("dkimKey") == "" {
		return b.Bytes(), nil
	}
	return e.sign(b.Bytes())
}

func (e email) sign(raw []byte) ([]byte, error) {
	key, err := privateKey(e.get("dkimKey"))
	if err != nil {
		return nil, err
	}
	headers := []string{"From", "To", "Cc", "Subject", "Date", "Message-ID", "MIME-Version", "Content-Type"}
	if own := e.get("dkimHeaderKeys"); own != "" {
		headers = strings.Split(own, ":")
	}
	skip := ":" + strings.ToLower(e.get("dkimSkipHeaderKeys")) + ":"
	var sign []string
	for _, h := range headers {
		if h = strings.TrimSpace(h); h != "" && !strings.Contains(skip, ":"+strings.ToLower(h)+":") {
			sign = append(sign, h)
		}
	}
	var out bytes.Buffer
	err = dkim.Sign(
		&out,
		bytes.NewReader(raw),
		&dkim.SignOptions{Domain: e.get("dkimDomain"), Selector: e.get("dkimSelector"), Signer: key, Hash: crypto.SHA256, HeaderKeys: sign},
	)
	if err != nil {
		return nil, fmt.Errorf("the DKIM signature: %w", err)
	}
	return out.Bytes(), nil
}

func privateKey(text string) (crypto.Signer, error) {
	block, _ := pem.Decode([]byte(text))
	if block == nil {
		return nil, errors.New("the DKIM key can't be read")
	}
	if k, err := x509.ParsePKCS1PrivateKey(block.Bytes); err == nil {
		return k, nil
	}
	k, err := x509.ParsePKCS8PrivateKey(block.Bytes)
	if s, ok := k.(crypto.Signer); err == nil && ok {
		return s, nil
	}
	return nil, errors.New("the DKIM key can't be read")
}

// deliver talks to the mail server. A password only ever goes over an encrypted line.
func (e email) deliver(ctx context.Context, from *mail.Address, to []string, raw []byte) error {
	host, port, mode := e.get("host"), e.get("port"), strings.ToLower(e.get("tls"))
	if port == "" {
		port = "587"
		if mode == "ssl" {
			port = "465"
		}
	}
	secure := &tls.Config{
		ServerName:         host,
		MinVersion:         tls.VersionTLS12,
		InsecureSkipVerify: e.yes("ignoreTlsError"),
	} // #nosec G402 -- a setting, off by default
	conn, err := (&net.Dialer{}).DialContext(ctx, "tcp", net.JoinHostPort(host, port))
	if err != nil {
		return err
	}
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	if mode == "ssl" {
		conn = tls.Client(conn, secure)
	}
	c, err := smtp.NewClient(conn, host)
	if err != nil {
		return errors.Join(err, conn.Close())
	}
	defer func() { _ = c.Close() }()
	if can, _ := c.Extension("STARTTLS"); mode != "ssl" && (can || mode == "starttls") {
		if err := c.StartTLS(secure); err != nil {
			return err
		}
	}
	if user := e.get("username"); user != "" {
		if err := c.Auth(smtp.PlainAuth("", user, e.get("password"), host)); err != nil {
			return fmt.Errorf("the mail server didn't accept the sign-in: %w", err)
		}
	}
	if err := c.Mail(from.Address); err != nil {
		return err
	}
	for _, a := range to {
		if err := c.Rcpt(a); err != nil {
			return err
		}
	}
	w, err := c.Data()
	if err != nil {
		return err
	}
	if _, err := w.Write(raw); err != nil {
		return err
	}
	if err := w.Close(); err != nil {
		return err
	}
	return c.Quit()
}
