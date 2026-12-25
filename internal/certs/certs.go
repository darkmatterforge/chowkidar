// Package certs turns certificates that people paste into what a connection needs.
package certs

import (
	"crypto/tls"
	"crypto/x509"
	"errors"
)

// Config returns the TLS settings for certificates and a key as PEM text, or nil when
// nothing was given.
func Config(ca, cert, key string, skipVerify bool) (*tls.Config, error) {
	if ca == "" && cert == "" && key == "" && !skipVerify {
		return nil, nil
	}
	out := &tls.Config{MinVersion: tls.VersionTLS12, InsecureSkipVerify: skipVerify} // #nosec G402 -- a setting, off by default
	if ca != "" {
		out.RootCAs = x509.NewCertPool()
		if !out.RootCAs.AppendCertsFromPEM([]byte(ca)) {
			return nil, errors.New("the CA certificate can't be read")
		}
	}
	if cert != "" || key != "" {
		pair, err := tls.X509KeyPair([]byte(cert), []byte(key))
		if err != nil {
			return nil, err
		}
		out.Certificates = []tls.Certificate{pair}
	}
	return out, nil
}
